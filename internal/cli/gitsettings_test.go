package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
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
