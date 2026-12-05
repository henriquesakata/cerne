package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	base, _ := filepath.EvalSymlinks(t.TempDir())
	main := filepath.Join(base, "my_proj v1.x") // Claude Code maps every non-alphanumeric to "-"
	if err := os.Mkdir(main, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, main, "init", "-q")
	gitIn(t, main, "commit", "-q", "--allow-empty", "-m", "x")
	wt := filepath.Join(main, ".claude", "worktrees", "w")
	gitIn(t, main, "worktree", "add", "-q", wt, "-b", "w")

	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(main, "-")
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

// F-0576 crit. 1: a cerne project in a subfolder of the repository reads the
// memory of that folder mapped onto the main checkout, from the main checkout
// and from a linked worktree alike.
func TestHarvestLocatesMemoryOfASubfolderProject(t *testing.T) {
	root := harvestEnv(t)
	main, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, main, "init", "-q")
	sub := filepath.Join(main, "svc", "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, main, "add", ".")
	gitIn(t, main, "commit", "-q", "-m", "x")
	wt := filepath.Join(main, ".claude", "worktrees", "w")
	gitIn(t, main, "worktree", "add", "-q", wt, "-b", "w")

	slug := func(p string) string { return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(p, "-") }
	rootMem := filepath.Join(root, "projects", slug(main), "memory")
	mem := filepath.Join(root, "projects", slug(sub), "memory")
	for _, d := range []string{rootMem, mem} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{sub, filepath.Join(wt, "svc", "api")} {
		if got, err := HarvestMemoryDir(dir, ""); err != nil || got != mem {
			t.Fatalf("from %s: got %q, %v; want %q", dir, got, err, mem)
		}
	}
}
