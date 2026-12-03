package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// TestSettingsGitCommitAsRefusesAgent: an agent's set or unset of
// git.commit_as is ErrHumanGate and leaves .cernerc byte for byte, while
// git.backend_branch stays open to it; a human's write lands under [git].
// F-0557 crit. 10, 11
func TestSettingsGitCommitAsRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"settings", "set", "git.commit_as", "user", "--scope", "project", "--dir", projDir},
		{"settings", "unset", "git.commit_as", "--scope", "project", "--dir", projDir},
	} {
		out, err := execCerne(t, args...)
		if !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("%v: err = %v (%s), want ErrHumanGate", args[1], err, out)
		}
		if after, _ := os.ReadFile(rc); string(after) != string(before) {
			t.Errorf("%v changed .cernerc:\n%s", args[1], after)
		}
	}
	if out, err := execCerne(t, "settings", "set", "git.backend_branch", "feature/cerne", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("agent on git.backend_branch: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "")
	if out, err := execCerne(t, "settings", "set", "git.commit_as", "user", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("human set: %v\n%s", err, out)
	}
	got, _ := os.ReadFile(rc)
	if s := string(got); !strings.Contains(s, "[git]") || !strings.Contains(s, `commit_as = "user"`) || !strings.Contains(s, `backend_branch = "feature/cerne"`) {
		t.Errorf(".cernerc:\n%s", s)
	}
	out, err := execCerne(t, "settings", "list", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"git.backend_branch", "git.commit_as"} {
		if !strings.Contains(out, id) {
			t.Errorf("settings list lacks %s:\n%s", id, out)
		}
	}
}

// cliSigningHome is the app package's signingHome for the CLI tests: HOME on a
// throwaway git config with the test identity and SSH signing key.
func cliSigningHome(t *testing.T) string {
	t.Helper()
	for _, bin := range []string{"git", "ssh-keygen"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not on PATH", bin)
		}
	}
	const email = "ada@example.com"
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// cerne drops GIT_CONFIG_GLOBAL (scrubbedEnv); point it at the same file so
	// the test's own git log verifies with this config (preflight sets /dev/null).
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	key := filepath.Join(home, "signing")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", email, "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(home, "allowed_signers")
	if err := os.WriteFile(allowed, []byte(email+" "+string(pub)), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := "[user]\n\tname = Ada Tester\n\temail = " + email + "\n\tsigningkey = " + filepath.ToSlash(key) +
		"\n[gpg]\n\tformat = ssh\n[gpg \"ssh\"]\n\tallowedSignersFile = " + filepath.ToSlash(allowed) + "\n[commit]\n\tgpgsign = true\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return email
}

func gitHeadSig(t *testing.T, dir, rev string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%G?|%ae|%ce", rev).CombinedOutput()
	if err != nil {
		t.Fatalf("git log %s %s: %v\n%s", dir, rev, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestInitCommitAsUser: init --commit-as user signs the backend's layout
// commit as the git user (no .cernerc exists yet to say so) and records the
// choice under [git]; an agent is refused, and a value outside cerne/user too.
// F-0557 crit. 6, 11
func TestInitCommitAsUser(t *testing.T) {
	email := cliSigningHome(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())

	t.Setenv("CERNE_ACTOR", "agent")
	refused := t.TempDir()
	if out, err := execInit(t, "--name", "Refused", "--backend", newOrigin(t), "--commit-as", "user", "--dir", refused); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("agent init --commit-as user: err = %v (%s), want ErrHumanGate", err, out)
	}
	if _, err := os.Stat(filepath.Join(refused, ".cernerc")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("refused init wrote .cernerc: %v", err)
	}
	t.Setenv("CERNE_ACTOR", "")
	if _, err := execInit(t, "--name", "Bad", "--backend", newOrigin(t), "--commit-as", "root", "--dir", t.TempDir()); !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Errorf("--commit-as root: err = %v, want ErrInvalidSettingValue", err)
	}

	origin, projDir := newOrigin(t), t.TempDir()
	if out, err := execInit(t, "--name", "Signed", "--backend", origin, "--commit-as", "user", "--dir", projDir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if got, want := gitHeadSig(t, origin, "main"), "G|"+email+"|"+email; got != want {
		t.Errorf("layout commit on the backend = %q, want %q", got, want)
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Git.AsUser() {
		t.Errorf(".cernerc [git] = %+v, want commit_as user", cfg.Git)
	}
}

// TestImportCommitsAsUser: a project made with the default identity and
// switched to commit_as = "user" afterwards gets its import commit signed as
// the git user: the import syncs the choice into the clone before it writes.
// F-0557 crit. 6
func TestImportCommitsAsUser(t *testing.T) {
	email := cliSigningHome(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "human")
	origin, projDir := newOrigin(t), t.TempDir()
	if out, err := execInit(t, "--name", "Imported", "--backend", origin, "--dir", projDir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if got := gitHeadSig(t, origin, "main"); got != "N|cerne@local|cerne@local" {
		t.Fatalf("layout commit = %q, want the unsigned cerne identity", got)
	}
	if out, err := execCerne(t, "settings", "set", "git.commit_as", "user", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("settings set: %v\n%s", err, out)
	}
	treeDir := t.TempDir()
	writeTree(t, treeDir, importFixtureFiles())
	if out, err := execCerne(t, "import", "--root", treeDir, "--yes", "--dir", projDir); err != nil {
		t.Fatalf("import: %v\n%s", err, out)
	}
	if got, want := gitHeadSig(t, origin, "main"), "G|"+email+"|"+email; got != want {
		t.Errorf("import commit on the backend = %q, want %q", got, want)
	}
}

// originBranch is the sha refs/heads/<branch> points at in the bare origin, ""
// when the branch does not exist there.
func originBranch(t *testing.T, origin, branch string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", origin, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// TestInitBackendBranch: init --backend-branch publishes the layout and every
// later write to that branch only, records it under [git], and the origin
// never gets a main.
// F-0557 crit. 7
func TestInitBackendBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to read the origin")
	}
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	if _, err := execInit(t, "--name", "BadRef", "--backend", newOrigin(t), "--backend-branch", "x:refs/heads/main", "--dir", t.TempDir()); !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Errorf("--backend-branch x:refs/heads/main: err = %v, want ErrInvalidSettingValue", err)
	}
	origin, projDir := newOrigin(t), t.TempDir()
	if out, err := execInit(t, "--name", "Branched", "--backend", origin, "--backend-branch", "feature/cerne", "--dir", projDir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	layout := originBranch(t, origin, "feature/cerne")
	if layout == "" {
		t.Fatal("origin has no feature/cerne after init")
	}
	if out, err := execCerne(t, "feature", "new", "Branch test", "--context", "Why it exists.", "--origin", "agent", "--dir", projDir); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	if got := originBranch(t, origin, "feature/cerne"); got == "" || got == layout {
		t.Errorf("feature/cerne did not advance past the layout commit (%s)", got)
	}
	if got := originBranch(t, origin, "main"); got != "" {
		t.Errorf("origin main = %s, want no main", got)
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Git.Branch() != "feature/cerne" {
		t.Errorf(".cernerc [git] = %+v", cfg.Git)
	}
}

// TestBackendBranchMismatchRefusesWrite: a project whose cache clone is on
// main, after git.backend_branch moved to another branch, refuses the write
// with ErrBranchMismatch and leaves origin main where it was.
// F-0557 crit. 9
func TestBackendBranchMismatchRefusesWrite(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git to read the origin")
	}
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	origin, projDir := newOrigin(t), t.TempDir()
	if out, err := execInit(t, "--name", "Moved", "--backend", origin, "--dir", projDir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	before := originBranch(t, origin, "main")
	if out, err := execCerne(t, "settings", "set", "git.backend_branch", "feature/cerne", "--scope", "project", "--dir", projDir); err != nil {
		t.Fatalf("settings set: %v\n%s", err, out)
	}
	_, err := execCerne(t, "feature", "new", "Should not land", "--context", "Why it exists.", "--origin", "agent", "--dir", projDir)
	if !errors.Is(err, gitback.ErrBranchMismatch) {
		t.Fatalf("write on a main clone with backend_branch feature/cerne: err = %v, want ErrBranchMismatch", err)
	}
	if got := originBranch(t, origin, "main"); got != before {
		t.Errorf("origin main moved %s -> %s", before, got)
	}
	if got := originBranch(t, origin, "feature/cerne"); got != "" {
		t.Errorf("origin feature/cerne = %s, want nothing published", got)
	}
}

// TestPushRuleRefusalPointsToGuide: a backend host that refuses a write by a
// repository rule makes the command fail with the host's text and the hint
// naming the guide and both [git] settings, which the reconcile path passes
// through untouched.
// F-0558 crit. 4
func TestPushRuleRefusalPointsToGuide(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /bin/sh for the hook")
	}
	projDir, origin, _ := setupProject(t)
	hook := "#!/bin/sh\ncat >/dev/null\necho 'GitLab: You are not allowed to push code to protected branches on this project.' >&2\nexit 1\n"
	if err := os.MkdirAll(filepath.Join(origin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "feature", "new", "Refused by the host", "--context", "ctx", "--dir", projDir)
	if !errors.Is(err, gitback.ErrPushRuleViolation) {
		t.Fatalf("feature new err = %v, want ErrPushRuleViolation\noutput: %s", err, out)
	}
	for _, want := range []string{"protected branches", `cerne guide "signed commits"`, "git.commit_as", "git.backend_branch"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}
