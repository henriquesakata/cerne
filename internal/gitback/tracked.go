package gitback

import (
	"errors"
	"fmt"
	"io/fs"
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

// TrackedUnder reports whether git tracks rel. The path is resolved first:
// from a relative or symlinked projDir the walk up would miss the repository
// and read a tracked folder as untracked.
func TrackedUnder(projDir, rel string) (bool, error) {
	abs, err := filepath.Abs(projDir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	if err != nil {
		return false, err
	}
	tracked, err := Tracked(abs, []string{rel})
	if !errors.Is(err, ErrNotRepo) {
		return len(tracked) > 0, err
	}
	// A broken .git (no HEAD, a worktree of a moved repository) also reads as
	// "not a repository", and it may track the folder.
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return false, errors.New("cannot open the git repository at " + dir)
		}
		if dir == filepath.Dir(dir) {
			return false, nil
		}
	}
}

// NestedRepo reports a .git below projDir on the way to rel: that repository's
// index, not the one TrackedUnder read, says what is versioned there.
func NestedRepo(projDir, rel string) bool {
	cur := projDir
	for _, c := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, c)
		if _, err := os.Lstat(filepath.Join(cur, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}
