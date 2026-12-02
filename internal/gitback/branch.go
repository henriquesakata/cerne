package gitback

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// CurrentBranch returns the branch checked out in workdir, or "" when HEAD is
// detached — so it never equals a configured pin branch (F-0102). It reads
// HEAD unresolved, so an unborn branch (fresh init, no commits yet) still
// reports its name. Linked worktrees resolve their own per-worktree HEAD via
// openRepo's commondir handling. ErrNotRepo when workdir is not a git
// repository.
func CurrentBranch(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return "", fmt.Errorf("%w: %s", ErrNotRepo, workdir)
	}
	if err != nil {
		return "", err
	}
	ref, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		return "", err
	}
	if ref.Type() != plumbing.SymbolicReference || !ref.Target().IsBranch() {
		return "", nil // detached HEAD
	}
	return ref.Target().Short(), nil
}

// DefaultBranch returns the repository's default branch: the target of
// refs/remotes/origin/HEAD when it is a symbolic ref, else the current branch
// (F-0546). "" when HEAD is detached and no origin/HEAD exists; ErrNotRepo
// when workdir is not a git repository.
func DefaultBranch(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return "", fmt.Errorf("%w: %s", ErrNotRepo, workdir)
	}
	if err != nil {
		return "", err
	}
	ref, err := repo.Reference("refs/remotes/origin/HEAD", false)
	if err == nil && ref.Type() == plumbing.SymbolicReference {
		return strings.TrimPrefix(ref.Target().String(), "refs/remotes/origin/"), nil
	}
	return CurrentBranch(workdir)
}

// WorktreeCount returns how many worktrees share workdir's repository: the
// main one plus the entries of <commondir>/worktrees (F-0546). 0 when workdir
// is not inside a git repository.
func WorktreeCount(workdir string) int {
	dir, err := filepath.Abs(workdir)
	if err != nil {
		return 0
	}
	for {
		fi, err := os.Stat(filepath.Join(dir, gitDirName))
		if err == nil {
			common := filepath.Join(dir, gitDirName)
			if !fi.IsDir() { // linked worktree: "gitdir: <common>/worktrees/<name>"
				raw, err := os.ReadFile(common)
				if err != nil {
					return 0
				}
				p := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(raw)), "gitdir:"))
				if !filepath.IsAbs(p) {
					p = filepath.Join(dir, p)
				}
				common = filepath.Dir(filepath.Dir(p))
			}
			entries, _ := os.ReadDir(filepath.Join(common, "worktrees"))
			n := 1
			for _, e := range entries {
				if e.IsDir() {
					n++
				}
			}
			return n
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return 0
		}
		dir = parent
	}
}
