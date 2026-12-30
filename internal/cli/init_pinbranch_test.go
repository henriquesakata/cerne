package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

func initPin(t *testing.T, dir string) (string, project.Config) {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	out, err := execInit(t, "--name", "pin", "--backend", newOrigin(t), "--dir", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	cfg, _, err := project.LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	return out, cfg
}

// F-0546 crit. 1, 3, 5: in a repository init pins docs.lock to the default
// branch, turns autocommit_lock on and says so in the closing.
func TestInitPinsDefaultBranch(t *testing.T) {
	dir := gitRepoDir(t)
	gitRun(t, dir, "checkout", "-q", "-b", "trunk")
	gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	gitRun(t, dir, "checkout", "-q", "-b", "feat/x")
	gitRun(t, dir, "update-ref", "refs/remotes/origin/trunk", "trunk")
	gitRun(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	out, cfg := initPin(t, dir)
	if cfg.PinBranch != "trunk" || !cfg.AutocommitLock {
		t.Fatalf("cfg pin_branch=%q autocommit_lock=%v, want trunk/true", cfg.PinBranch, cfg.AutocommitLock)
	}
	if !strings.Contains(out, "docs.lock is pinned to trunk") {
		t.Errorf("closing misses the pin line:\n%s", out)
	}
}

// F-0546 crit. 1: an unborn branch (no commit) still pins to its name.
func TestInitPinsUnbornBranch(t *testing.T) {
	_, cfg := initPin(t, gitRepoDir(t))
	if cfg.PinBranch == "" || !cfg.AutocommitLock {
		t.Fatalf("cfg = %+v, want pin_branch and autocommit_lock", cfg)
	}
}

// F-0546 crit. 2, 5: outside a repository, or detached, init writes neither key.
func TestInitWritesNoPinOutsideBranch(t *testing.T) {
	detached := gitRepoDir(t)
	gitRun(t, detached, "commit", "-q", "--allow-empty", "-m", "init")
	gitRun(t, detached, "checkout", "-q", "--detach")
	for name, dir := range map[string]string{"no repo": t.TempDir(), "detached": detached} {
		out, cfg := initPin(t, dir)
		if cfg.PinBranch != "" || cfg.AutocommitLock {
			t.Errorf("%s: cfg = %+v, want no pin keys", name, cfg)
		}
		if strings.Contains(out, "docs.lock is pinned") {
			t.Errorf("%s: closing has the pin line:\n%s", name, out)
		}
	}
}

// F-0546 crit. 4: init refuses an existing .cernerc and leaves its keys alone.
func TestInitKeepsExistingCernerc(t *testing.T) {
	dir := gitRepoDir(t)
	rc := filepath.Join(dir, ".cernerc")
	body := "project_id = \"old\"\nbackend = \"/x\"\npin_branch = \"keep\"\n"
	if err := os.WriteFile(rc, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	if _, err := execInit(t, "--name", "pin", "--backend", newOrigin(t), "--dir", dir); err == nil {
		t.Fatal("init over an existing .cernerc must refuse")
	}
	if got, _ := os.ReadFile(rc); string(got) != body {
		t.Fatalf(".cernerc changed:\n%s", got)
	}
}

// F-0809 crit. 13: init --knowledge publishes the pin too, says how to undo it,
// and writes it only with pin_branch; a plain init leaves it off.
func TestInitKnowledgePushesPin(t *testing.T) {
	const undo = "cerne settings set push_pin false --scope project"
	run := func(dir string, args ...string) (string, project.Config) {
		t.Helper()
		t.Setenv("CERNE_CACHE_DIR", t.TempDir())
		out, err := execInit(t, append([]string{"--name", "pin", "--backend", newOrigin(t), "--dir", dir}, args...)...)
		if err != nil {
			t.Fatalf("init: %v\n%s", err, out)
		}
		cfg, _, err := project.LoadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		return out, cfg
	}
	// The new repository has no origin yet: the closing promises no push.
	if out, cfg := run(gitRepoDir(t), "--knowledge"); !cfg.PushPin || cfg.PinBranch == "" || !strings.Contains(out, undo) || !strings.Contains(out, "once this repository has an origin") {
		t.Errorf("knowledge: push_pin=%v pin_branch=%q, want both, the condition and the undo:\n%s", cfg.PushPin, cfg.PinBranch, out)
	}
	if out, cfg := run(t.TempDir(), "--knowledge"); cfg.PushPin || strings.Contains(out, "push_pin") {
		t.Errorf("knowledge outside a repository: push_pin=%v:\n%s", cfg.PushPin, out)
	}
	if out, cfg := run(gitRepoDir(t)); cfg.PushPin || strings.Contains(out, "push_pin") {
		t.Errorf("code project: push_pin=%v:\n%s", cfg.PushPin, out)
	}
}
