package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

const signerEmail = "ada@example.com"

// signingHome points HOME at a fresh git config with the test identity and a
// throwaway SSH signing key (commit.gpgsign on), so the git children of the
// write paths sign with it and never with the machine's own key.
func signingHome(t *testing.T) {
	t.Helper()
	for _, bin := range []string{"git", "ssh-keygen"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s is not on PATH", bin)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// cerne drops GIT_CONFIG_GLOBAL (scrubbedEnv); point it at the same file so
	// the test's own git log verifies with this config (preflight sets /dev/null).
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	key := filepath.Join(home, "signing")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", signerEmail, "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := filepath.Join(home, "allowed_signers")
	if err := os.WriteFile(allowed, []byte(signerEmail+" "+string(pub)), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := "[user]\n\tname = Ada Tester\n\temail = " + signerEmail + "\n\tsigningkey = " + filepath.ToSlash(key) +
		"\n[gpg]\n\tformat = ssh\n[gpg \"ssh\"]\n\tallowedSignersFile = " + filepath.ToSlash(allowed) + "\n[commit]\n\tgpgsign = true\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

// headSig is the signature status and author/committer emails of dir's HEAD.
func headSig(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%G?|%ae|%ce").CombinedOutput()
	if err != nil {
		t.Fatalf("git log %s: %v\n%s", dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestWritePathsFollowCommitAs: with [git] commit_as = "user" in .cernerc the
// reconcile path, the mutate path and the docs.lock pin in the project repo
// all commit signed as the git user, and the backend origin receives that
// commit; switching the key back makes the next write the cerne identity again.
// F-0557 crit. 5, 6
func TestWritePathsFollowCommitAs(t *testing.T) {
	signingHome(t)
	cfg := project.Config{ProjectID: "demo", AutocommitLock: true, Git: project.GitConfig{CommitAs: "user"}}
	repoDir, projDir := newSnapshotBackendWithConfig(t, cfg)
	want := "G|" + signerEmail + "|" + signerEmail

	mutateOnce(t, repoDir, projDir) // ReconcileCommitPush
	if got := headSig(t, repoDir); got != want {
		t.Errorf("reconcile commit = %q, want %q", got, want)
	}
	pushed := headSig(t, filepath.Join(filepath.Dir(repoDir), "origin.git"))
	if pushed != want {
		t.Errorf("origin HEAD = %q, want the signed commit %q", pushed, want)
	}
	FlushAutocommits()
	if got := headSig(t, projDir); got != want {
		t.Errorf("docs.lock pin = %q, want %q", got, want)
	}

	err := mutateAndSnapshot(repoDir, projDir, false, func() (string, error) {
		return "cerne: mutate", os.WriteFile(filepath.Join(repoDir, "mutated.txt"), []byte("m"), 0o644)
	})
	if err != nil {
		t.Fatalf("mutateAndSnapshot: %v", err)
	}
	if got := headSig(t, repoDir); got != want {
		t.Errorf("mutate commit = %q, want %q", got, want)
	}

	cfg.Git = project.GitConfig{}
	cfg.Backend = mustBackend(t, projDir)
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "again.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	mutateOnce(t, repoDir, projDir)
	if got := headSig(t, repoDir); got != "N|cerne@local|cerne@local" {
		t.Errorf("after commit_as was removed = %q, want the unsigned cerne identity", got)
	}
}

func mustBackend(t *testing.T, projDir string) string {
	t.Helper()
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Backend
}

// TestSyncBackendReadsOnlyProjDir: a projDir without .cernerc is the cerne
// identity even under a project that opts in — never the config of a project
// above it.
func TestSyncBackendReadsOnlyProjDir(t *testing.T) {
	signingHome(t)
	repoDir, projDir := newSnapshotBackendWithConfig(t, project.Config{ProjectID: "demo", Git: project.GitConfig{CommitAs: "user"}})
	nested := filepath.Join(projDir, "sub")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	before, _ := gitback.HeadSHA(repoDir)
	// The snapshot step after the push wants a docs.lock in projDir and may
	// fail here; the commit has landed by then, and it is what this test reads.
	_ = CommitAndSnapshot(repoDir, nested, "cerne: nested")
	if after, _ := gitback.HeadSHA(repoDir); after == before {
		t.Fatal("no commit landed")
	}
	if got := headSig(t, repoDir); !strings.HasSuffix(got, "|cerne@local|cerne@local") {
		t.Errorf("commit for a projDir without .cernerc = %q, want the cerne identity", got)
	}
}

// TestProjectGitRefusesABadBranch: a .cernerc edited by hand (or by a
// collaborator) with an invalid backend_branch fails the write at the sync,
// before any refspec is built from it.
// F-0557 crit. 7
func TestProjectGitRefusesABadBranch(t *testing.T) {
	projDir := t.TempDir()
	rc := "project_id = \"demo\"\nbackend = \"x\"\n\n[git]\nbackend_branch = \"x:refs/heads/main\"\n"
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(rc), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectGit(projDir); !errors.Is(err, project.ErrInvalidSettingValue) {
		t.Errorf("ProjectGit = %v, want ErrInvalidSettingValue", err)
	}
}

// TestSyncCommitAndPushHoldsTheLock: the identity sync and the commit of a
// bootstrap write (import, the UI's project registration) run under the
// backend lock, so another process holding it never sees the clone's choice
// change under its own commit.
// F-0557 crit. 6
func TestSyncCommitAndPushHoldsTheLock(t *testing.T) {
	signingHome(t)
	repoDir, projDir := newSnapshotBackendWithConfig(t, project.Config{ProjectID: "demo", Git: project.GitConfig{CommitAs: "user"}})
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_ = gitback.WithLock(gitback.LockPath(repoDir), func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	go func() {
		_, err := SyncCommitAndPush(repoDir, projDir, "cerne: import 1 document(s)")
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	if out, _ := exec.Command("git", "-C", repoDir, "config", "--get", "cerne.commitas").Output(); len(out) != 0 {
		t.Errorf("the clone's identity changed to %q while another process held the lock", strings.TrimSpace(string(out)))
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("SyncCommitAndPush: %v", err)
	}
	if got := headSig(t, repoDir); got != "G|"+signerEmail+"|"+signerEmail {
		t.Errorf("commit = %q, want signed as the git user", got)
	}
}
