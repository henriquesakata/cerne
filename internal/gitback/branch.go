package gitback

import (
	"errors"
	"fmt"
	"strings"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// CurrentBranch returns the branch checked out in workdir, or "" when HEAD is
// detached — so it never equals a configured pin branch (F-0102). It reads
// HEAD unresolved, so an unborn branch (fresh init, no commits yet) still
// reports its name. A subfolder of a repository resolves to that repository
// (B-0125). Linked worktrees resolve their own per-worktree HEAD via
// openRepo's commondir handling. ErrNotRepo when workdir is not a git
// repository.
func CurrentBranch(workdir string) (string, error) {
	repo, err := openProjectRepo(workdir)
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
	repo, err := openProjectRepo(workdir)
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
