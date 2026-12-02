package gitback

import (
	"errors"
	"fmt"
	"strings"

	git "github.com/go-git/go-git/v5"
)

// Tracked returns the subset of paths (slash-separated, relative to workdir)
// the git index of workdir tracks, either as a file or as a folder with a
// tracked file under it (B-0099). It reads the worktree's own index through
// openRepo: no subprocess, no network. ErrNotRepo when workdir is not a git
// repository root.
func Tracked(workdir string, paths []string) ([]string, error) {
	repo, err := openRepo(workdir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return nil, fmt.Errorf("%w: %s", ErrNotRepo, workdir)
	}
	if err != nil {
		return nil, err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range paths {
		for _, e := range idx.Entries {
			if e.Name == p || strings.HasPrefix(e.Name, p+"/") {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}
