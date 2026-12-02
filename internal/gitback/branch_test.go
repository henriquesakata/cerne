package gitback

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

func TestCurrentBranchOnBranch(t *testing.T) {
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	writeFile(t, dir, "a.txt", "hi")
	if _, err := CommitAll(dir, "init"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.Checkout(&git.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName("feature/x"),
		Create: true,
	}); err != nil {
		t.Fatalf("checkout -b feature/x: %v", err)
	}
	got, err := CurrentBranch(dir)
	if err != nil {
		t.Fatalf("CurrentBranch: %v", err)
	}
	if got != "feature/x" {
		t.Fatalf("CurrentBranch = %q, want %q", got, "feature/x")
	}
}

// An unborn branch (fresh init, no commits) still has a name: HEAD is symbolic.
func TestCurrentBranchUnborn(t *testing.T) {
	dir := t.TempDir()
	if _, err := git.PlainInit(dir, false); err != nil {
		t.Fatalf("init: %v", err)
	}
	got, err := CurrentBranch(dir)
	if err != nil {
		t.Fatalf("CurrentBranch: %v", err)
	}
	if got != "master" {
		t.Fatalf("CurrentBranch = %q, want %q (go-git init default)", got, "master")
	}
}

// Criterion 6: detached HEAD reports "" (never equals a configured pin branch).
func TestCurrentBranchDetached(t *testing.T) {
	dir := t.TempDir()
	repo, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	writeFile(t, dir, "a.txt", "hi")
	sha, err := CommitAll(dir, "init")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if err := wt.Checkout(&git.CheckoutOptions{Hash: plumbing.NewHash(sha)}); err != nil {
		t.Fatalf("detach: %v", err)
	}
	got, err := CurrentBranch(dir)
	if err != nil {
		t.Fatalf("CurrentBranch detached: %v", err)
	}
	if got != "" {
		t.Fatalf("CurrentBranch detached = %q, want empty", got)
	}
}

func TestCurrentBranchNotRepo(t *testing.T) {
	_, err := CurrentBranch(t.TempDir())
	if !errors.Is(err, ErrNotRepo) {
		t.Fatalf("CurrentBranch err = %v, want ErrNotRepo", err)
	}
}

// Criterion 7: a parallel linked worktree reports its own branch, not the main
// checkout's. Needs the git binary (go-git cannot create worktrees); the repo
// it produces also carries extensions.worktreeConfig-style layout (gitdir file
// + commondir), so this doubles as the tolerant-open coverage for reads.
func TestCurrentBranchLinkedWorktree(t *testing.T) {
	main, wtDir := linkedWorktree(t)
	got, err := CurrentBranch(wtDir)
	if err != nil {
		t.Fatalf("CurrentBranch(worktree): %v", err)
	}
	if got != "wt-branch" {
		t.Fatalf("CurrentBranch(worktree) = %q, want %q", got, "wt-branch")
	}
	// The main checkout is unaffected.
	got, err = CurrentBranch(main)
	if err != nil {
		t.Fatalf("CurrentBranch(main): %v", err)
	}
	if got != "main" {
		t.Fatalf("CurrentBranch(main) = %q, want %q", got, "main")
	}
}

func TestDefaultBranch(t *testing.T) {
	const originHead = plumbing.ReferenceName("refs/remotes/origin/HEAD")
	newRepo := func(t *testing.T) (string, *git.Repository) {
		dir := t.TempDir()
		repo, err := git.PlainInit(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir, "a.txt", "hi")
		if _, err := CommitAll(dir, "init"); err != nil {
			t.Fatal(err)
		}
		wt, _ := repo.Worktree()
		if err := wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName("feat/x"), Create: true}); err != nil {
			t.Fatal(err)
		}
		return dir, repo
	}

	// F-0546 crit. 1: origin/HEAD wins over the current branch.
	t.Run("origin HEAD", func(t *testing.T) {
		dir, repo := newRepo(t)
		if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(originHead, "refs/remotes/origin/trunk")); err != nil {
			t.Fatal(err)
		}
		if got, err := DefaultBranch(dir); err != nil || got != "trunk" {
			t.Fatalf("DefaultBranch = %q, %v; want trunk", got, err)
		}
	})
	// F-0546 crit. 1: no remote falls back to the current branch.
	t.Run("no remote", func(t *testing.T) {
		dir, _ := newRepo(t)
		if got, err := DefaultBranch(dir); err != nil || got != "feat/x" {
			t.Fatalf("DefaultBranch = %q, %v; want feat/x", got, err)
		}
	})
	// F-0546 crit. 2: detached HEAD yields "".
	t.Run("detached", func(t *testing.T) {
		dir, repo := newRepo(t)
		h, _ := repo.Head()
		if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.HEAD, h.Hash())); err != nil {
			t.Fatal(err)
		}
		if got, err := DefaultBranch(dir); err != nil || got != "" {
			t.Fatalf("DefaultBranch = %q, %v; want empty", got, err)
		}
	})
	// F-0546 crit. 2: outside git is ErrNotRepo.
	t.Run("not a repo", func(t *testing.T) {
		if _, err := DefaultBranch(t.TempDir()); !errors.Is(err, ErrNotRepo) {
			t.Fatalf("err = %v, want ErrNotRepo", err)
		}
	})
}

// F-0546 crit. 1: in a linked worktree on feature/x the shared origin/HEAD
// (main) still wins; and a slashed origin/HEAD target keeps its slash.
// Both pin existing behavior (passed on the first run).
func TestDefaultBranchLinkedWorktreeAndSlash(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	run("commit", "-q", "--allow-empty", "-m", "init")
	run("update-ref", "refs/remotes/origin/main", "main")
	run("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	wt := filepath.Join(t.TempDir(), "wt")
	run("worktree", "add", "-q", wt, "-b", "feature/x")
	if got, err := DefaultBranch(wt); err != nil || got != "main" {
		t.Fatalf("linked worktree: DefaultBranch = %q, %v; want main", got, err)
	}
	run("update-ref", "refs/remotes/origin/feature/x", "main")
	run("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/feature/x")
	if got, err := DefaultBranch(dir); err != nil || got != "feature/x" {
		t.Fatalf("slash: DefaultBranch = %q, %v; want feature/x", got, err)
	}
}
