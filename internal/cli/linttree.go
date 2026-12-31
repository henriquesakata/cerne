package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/oslock"
)

// keptTreeName is the copy of the base that lint --staged and push --dry-run
// keep in the project cache between calls (F-0805). Its name is not one
// sweepStaleTrees removes. It goes away with the project cache.
const keptTreeName = "lintbase"

// errNotAFile is a file of the clone the copy cannot mirror, as a symlink.
var errNotAFile = errors.New("not a regular file")

// keptTree holds the kept copy, brought in line with the clone at repoDir,
// until release. It does not wait for a copy another check holds
// (oslock.ErrHeld). A copy it cannot bring in line is thrown away and made
// again.
func keptTree(repoDir string) (root string, release func(), err error) {
	root = filepath.Join(filepath.Dir(repoDir), keptTreeName)
	lock, err := os.OpenFile(root+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return "", nil, err
	}
	release = func() { _ = lock.Close() }
	if err = oslock.TryLock(lock); err == nil {
		if err = syncTree(repoDir, root); err != nil {
			_ = os.RemoveAll(root)
			err = syncTree(repoDir, root)
		}
		if err == nil {
			return root, release, nil
		}
		_ = os.RemoveAll(root)
	}
	release()
	return "", nil, err
}

// syncTree makes dst hold what a tree of links to src would: the files of
// stagedSubtrees and nothing else. A file stays when its size and time are the
// source's, so whatever a check left there, or half wrote, is replaced.
func syncTree(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	ents, err := os.ReadDir(dst)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if !slices.Contains(stagedSubtrees, e.Name()) {
			if err := os.RemoveAll(filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
	}
	for _, sub := range stagedSubtrees {
		if err := syncSubtree(filepath.Join(src, sub), filepath.Join(dst, sub)); err != nil {
			return err
		}
	}
	return nil
}

func syncSubtree(src, dst string) error {
	want, err := treeEntries(src)
	if err != nil {
		return err
	}
	have, err := treeEntries(dst)
	if err != nil {
		return err
	}
	// What goes, goes first: a name that changed only its case is one file here.
	for rel, old := range have {
		if now, ok := want[rel]; !ok || now.IsDir() != old.IsDir() {
			if err := os.RemoveAll(filepath.Join(dst, rel)); err != nil {
				return err
			}
			delete(have, rel)
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(want)) { // a folder before what it holds
		now, target := want[rel], filepath.Join(dst, rel)
		old, ok := have[rel]
		switch {
		case now.IsDir():
			err = os.MkdirAll(target, 0o755)
		case !ok || old.Size() != now.Size() || !old.ModTime().Equal(now.ModTime()):
			err = copyFile(filepath.Join(src, rel), target, now)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// treeEntries maps the path, relative to dir, of everything under it; empty
// when dir is not a folder.
func treeEntries(dir string) (map[string]fs.FileInfo, error) {
	out := map[string]fs.FileInfo{}
	if info, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
		return out, nil
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("%w: %s", errNotAFile, p)
		}
		rel, err := filepath.Rel(dir, p)
		out[rel] = info
		return err
	})
	return out, err
}

// copyFile writes src at dst as a new file with the time info had before the
// read: a source that changes meanwhile no longer matches it.
func copyFile(src, dst string, info fs.FileInfo) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}
