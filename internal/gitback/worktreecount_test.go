package gitback

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// F-0546 crit. 6: the main worktree and a linked one both see two worktrees;
// a directory outside git sees none.
func TestWorktreeCount(t *testing.T) {
	if n := WorktreeCount(t.TempDir()); n != 0 {
		t.Fatalf("outside git = %d, want 0", n)
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("commit", "-q", "--allow-empty", "-m", "init")
	if n := WorktreeCount(dir); n != 1 {
		t.Fatalf("one worktree = %d, want 1", n)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	run("worktree", "add", "-q", wt, "-b", "other")
	for _, d := range []string{dir, wt} {
		if n := WorktreeCount(d); n != 2 {
			t.Fatalf("WorktreeCount(%s) = %d, want 2", d, n)
		}
	}
}
