package gitback

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	git "github.com/go-git/go-git/v5"
	"golang.org/x/text/unicode/norm"
)

// Tracked returns the subset of paths (slash-separated, relative to workdir)
// the git index of workdir tracks, either as a file or as a folder with a
// tracked file under it (B-0099). It reads the worktree's own index through
// openRepo: no subprocess, no network. A workdir in a subfolder of a larger
// repository is looked up with its own prefix. Letter case and the spelling of
// accents are ignored: a macOS or Windows disk reaches the same file under
// another one, and a tracked path must not read as untracked (F-0758). ErrNotRepo when no enclosing
// git repository exists.
func Tracked(workdir string, paths []string) ([]string, error) {
	root, prefix := workdir, ""
	for {
		if _, err := os.Stat(filepath.Join(root, gitDirName)); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			return nil, fmt.Errorf("%w: %s", ErrNotRepo, workdir)
		}
		root = parent
	}
	if rel, err := filepath.Rel(root, workdir); err == nil && rel != "." {
		prefix = filepath.ToSlash(rel) + "/"
	}
	repo, err := openRepo(root)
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
	fold := func(s string) string { return norm.NFC.String(strings.ToLower(s)) }
	names := make([]string, len(idx.Entries))
	for i, e := range idx.Entries {
		names[i] = fold(e.Name)
	}
	var out []string
	for _, p := range paths {
		want := fold(prefix + p)
		for _, n := range names {
			if n == want || strings.HasPrefix(n, want+"/") {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}
