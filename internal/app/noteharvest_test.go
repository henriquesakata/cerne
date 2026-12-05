package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// harvestEnv points every Claude root at a fixture and returns it (F-0576):
// no test may reach the machine's real memory.
func harvestEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("HOME", t.TempDir())
	return root
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// F-0576 crit. 1
func TestHarvestLocatesMemoryOfTheMainCheckoutFromAWorktree(t *testing.T) {
	root := harvestEnv(t)
	main, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, main, "init", "-q")
	gitIn(t, main, "commit", "-q", "--allow-empty", "-m", "x")
	wt := filepath.Join(main, ".claude", "worktrees", "w")
	gitIn(t, main, "worktree", "add", "-q", wt, "-b", "w")

	slug := strings.NewReplacer("/", "-", ".", "-").Replace(main)
	mem := filepath.Join(root, "projects", slug, "memory")
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{main, wt} {
		got, err := HarvestMemoryDir(dir, "")
		if err != nil || got != mem {
			t.Fatalf("from %s: got %q, %v; want %q", dir, got, err, mem)
		}
	}
	other := t.TempDir()
	if got, err := HarvestMemoryDir(main, other); err != nil || got != other {
		t.Fatalf("--from: got %q, %v", got, err)
	}
}

// F-0576 crit. 1
func TestHarvestMissingMemoryFolderIsASentinel(t *testing.T) {
	harvestEnv(t)
	main, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, main, "init", "-q")
	if _, err := HarvestMemoryDir(main, ""); !errors.Is(err, ErrNoMemoryDir) {
		t.Fatalf("err = %v", err)
	}
	if _, err := HarvestMemoryDir(main, filepath.Join(main, "nope")); !errors.Is(err, ErrNoMemoryDir) {
		t.Fatalf("--from err = %v", err)
	}
}
