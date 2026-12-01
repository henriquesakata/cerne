package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0545: real git runs the post-merge, post-checkout and post-rewrite hooks
// `cerne hook install` writes. The cerne those hooks find on PATH is this test
// binary: CERNE_TEST_UI_HELPER makes it run Root() (uiHelperMain), so no build.

// cerneOnPath puts this test binary on PATH under the name cerne.
func cerneOnPath(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell git hooks")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(exe, filepath.Join(bin, "cerne")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CERNE_TEST_UI_HELPER", "1")
}

// commitPush commits every change in clone and pushes it to main.
func commitPush(t *testing.T, clone, msg string) {
	t.Helper()
	gitIn(t, clone, "add", "-A")
	gitIn(t, clone, "commit", "-q", "--no-verify", "-m", msg)
	gitIn(t, clone, "push", "-q", "origin", "HEAD:main")
}

// assertSuperpowersSkills fails unless both optional skills are in dir's
// .claude/skills exactly when want.
func assertSuperpowersSkills(t *testing.T, dir string, want bool, after string) {
	t.Helper()
	for _, name := range superpowersSkillNames {
		_, err := os.Stat(filepath.Join(dir, ".claude", "skills", name, "SKILL.md"))
		if got := err == nil; got != want {
			t.Fatalf("after %s: %s present = %v, want %v", after, name, got, want)
		}
	}
}

func TestGitPullAndCheckoutSyncSuperpowersSkills(t *testing.T) { // F-0545 crit. 2
	cerneOnPath(t)
	base := t.TempDir()
	origin, c1, c2 := filepath.Join(base, "origin.git"), filepath.Join(base, "c1"), filepath.Join(base, "c2")
	gitIn(t, base, "init", "-q", "--bare", "-b", "main", origin)
	gitIn(t, base, "clone", "-q", origin, c1)
	if err := project.SaveConfig(c1, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	commitPush(t, c1, "setup")
	gitIn(t, base, "clone", "-q", origin, c2)
	if out, err := execCerne(t, "hook", "install", "--dir", c2); err != nil {
		t.Fatalf("hook install: %v\n%s", err, out)
	}

	if err := project.SetSuperpowersSkills(c1, true); err != nil {
		t.Fatal(err)
	}
	commitPush(t, c1, "superpowers on")
	on := strings.TrimSpace(gitIn(t, c1, "rev-parse", "HEAD"))
	out := gitIn(t, c2, "pull", "-q", "--no-rebase", "origin", "main")
	assertSuperpowersSkills(t, c2, true, "git pull (merge)")
	if !strings.Contains(out, "cerne: Superpowers skills synced with skills.superpowers") {
		t.Fatalf("the pull does not say what the hook synced:\n%s", out)
	}

	if err := project.SetSuperpowersSkills(c1, false); err != nil {
		t.Fatal(err)
	}
	commitPush(t, c1, "superpowers off")
	if err := os.WriteFile(filepath.Join(c2, "local.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, c2, "add", "local.txt")
	gitIn(t, c2, "commit", "-q", "--no-verify", "-m", "local work")
	gitIn(t, c2, "pull", "-q", "--rebase", "origin", "main") // a real rebase: post-checkout, then post-rewrite
	assertSuperpowersSkills(t, c2, false, "git pull --rebase")

	gitIn(t, c2, "checkout", "-q", on)
	assertSuperpowersSkills(t, c2, true, "git checkout of the commit that turned it on")
	gitIn(t, c2, "checkout", "-q", "main")
	assertSuperpowersSkills(t, c2, false, "git checkout main")

	// The replayed local commit carries the choice: only post-rewrite, at the
	// end of the rebase, sees the tree it leaves.
	if err := project.SetSuperpowersSkills(c2, true); err != nil {
		t.Fatal(err)
	}
	gitIn(t, c2, "commit", "-q", "--no-verify", "-am", "superpowers on, locally")
	if err := os.WriteFile(filepath.Join(c1, "other.txt"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitPush(t, c1, "unrelated")
	gitIn(t, c2, "pull", "-q", "--rebase", "origin", "main")
	assertSuperpowersSkills(t, c2, true, "git pull --rebase replaying a commit that turns it on")
}

// .git/hooks never travels in a clone: the pull, the routine sync point,
// installs the sync hooks the way it re-registers the merge driver.
func TestPullInstallsSyncGitHooks(t *testing.T) { // F-0545 crit. 2
	projDir, _, _ := setupGitProject(t)
	for _, slot := range []string{"post-merge", "post-checkout", "post-rewrite"} {
		if err := os.Remove(filepath.Join(projDir, ".git", "hooks", slot)); err != nil {
			t.Fatalf("init did not install %s: %v", slot, err)
		}
	}
	_, stderr, err := execCerneSplit(t, "pull", "--dir", projDir)
	if err != nil {
		t.Fatalf("pull: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "cerne: installed the git hooks post-merge, post-checkout, post-rewrite") {
		t.Fatalf("pull does not say it installed the hooks:\n%s", stderr)
	}
	for _, slot := range []string{"post-merge", "post-checkout", "post-rewrite"} {
		if b, err := os.ReadFile(filepath.Join(projDir, ".git", "hooks", slot)); err != nil || !strings.Contains(string(b), "cerne skill sync-optional") {
			t.Fatalf("%s after pull: %v\n%s", slot, err, b)
		}
	}
	if _, stderr, err = execCerneSplit(t, "pull", "--dir", projDir); err != nil || strings.Contains(stderr, "git hooks") {
		t.Fatalf("second pull: %v\n%s", err, stderr)
	}
}

// gitEnv runs git in dir with env as its whole environment.
func gitEnv(t *testing.T, dir string, env []string, args ...string) (stderr string, err error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, env
	var e bytes.Buffer
	cmd.Stderr = &e
	err = cmd.Run()
	return e.String(), err
}

// hookedRepo is a committed repository with the three sync hooks and a
// .cernerc choosing the Superpowers skills.
func hookedRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	initGitRepo(t, dir, "main")
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSuperpowersSkills(dir, true); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--no-verify", "-m", "init")
	for _, r := range hooks.InstallSyncGitHooks(dir) {
		if r.Status != hooks.StatusCreated {
			t.Fatalf("%s: %+v", r.Asset, r)
		}
	}
	return dir
}

func TestSyncGitHookFailOpen(t *testing.T) { // F-0545 crit. 3
	if runtime.GOOS == "windows" {
		t.Skip("shell git hooks")
	}
	t.Run("cerne not on PATH", func(t *testing.T) {
		dir := hookedRepo(t)
		gitPath, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		shPath, err := exec.LookPath("sh")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Dir(gitPath) + string(os.PathListSeparator) + filepath.Dir(shPath)
		for _, d := range filepath.SplitList(path) {
			if _, err := os.Stat(filepath.Join(d, "cerne")); err == nil {
				t.Skipf("cerne sits beside git or sh in %s", d)
			}
		}
		stderr, err := gitEnv(t, dir, []string{"PATH=" + path, "HOME=" + t.TempDir()}, "checkout", "-q", "-b", "x")
		if err != nil {
			t.Fatalf("git checkout failed without cerne on PATH: %v\n%s", err, stderr)
		}
		if lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "cerne: not on PATH") {
			t.Fatalf("stderr = %q, want one line saying cerne is not on PATH", stderr)
		}
	})
	t.Run("sync fails", func(t *testing.T) {
		cerneOnPath(t)
		dir := hookedRepo(t)
		if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".claude", "skills"), []byte("not a folder"), 0o644); err != nil {
			t.Fatal(err)
		}
		stderr, err := gitEnv(t, dir, os.Environ(), "checkout", "-q", "-b", "y")
		if err != nil {
			t.Fatalf("git checkout failed on a sync error: %v\n%s", err, stderr)
		}
		if lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "cerne: Superpowers skills not synced") {
			t.Fatalf("stderr = %q, want one line with the sync error", stderr)
		}
	})
}

// With hooks.auto_refresh off the hooks would change nothing, so the pull
// does not write them (the explicit cerne hook install still does).
func TestPullSkipsSyncGitHooksWithAutoRefreshOff(t *testing.T) { // F-0545 crit. 5
	projDir, _, _ := setupGitProject(t)
	if err := project.SetSettingValue(projDir, "hooks.auto_refresh", project.ScopeProject, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(projDir, ".git", "hooks", "post-merge")); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := execCerneSplit(t, "pull", "--dir", projDir); err != nil || strings.Contains(stderr, "git hooks") {
		t.Fatalf("pull: %v\n%s", err, stderr)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".git", "hooks", "post-merge")); !os.IsNotExist(err) {
		t.Fatalf("pull wrote post-merge with hooks.auto_refresh off (stat %v)", err)
	}
}

// The block appended to a foreign hook runs after it under real git, and the
// checkout keeps the foreign hook's exit status.
func TestSyncBlockRunsAfterForeignHook(t *testing.T) { // F-0545 crit. 1, F-0545 crit. 2
	cerneOnPath(t)
	dir := t.TempDir()
	initGitRepo(t, dir, "main")
	if err := project.SaveConfig(dir, project.Config{ProjectID: "p", Backend: "/tmp/b"}); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSuperpowersSkills(dir, true); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--no-verify", "-m", "init")
	ran := filepath.Join(t.TempDir(), "foreign-ran")
	foreign := "#!/bin/sh\ntouch '" + ran + "'\nfalse\n"
	if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "post-checkout"), []byte(foreign), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, r := range hooks.InstallSyncGitHooks(dir) {
		if r.Asset == "post-checkout" && r.Status != hooks.StatusUpdated {
			t.Fatalf("post-checkout: %+v, want updated", r)
		}
	}
	stderr, err := gitEnv(t, dir, os.Environ(), "checkout", "-q", "-b", "x")
	if err == nil {
		t.Fatalf("git checkout exit 0: the foreign hook's failing status was lost\n%s", stderr)
	}
	if _, serr := os.Stat(ran); serr != nil {
		t.Fatalf("the foreign hook did not run: %v", serr)
	}
	assertSuperpowersSkills(t, dir, true, "git checkout through a foreign post-checkout")
}
