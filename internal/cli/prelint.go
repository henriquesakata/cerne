package cli

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
)

// linkFile is a variable so a test can force the copy fallback (F-0404).
var linkFile = os.Link

// staleTreeAge is how old an orphaned stagedlint-* tree must be to be swept.
const staleTreeAge = 24 * time.Hour

// sweepStaleTrees removes stagedlint-* trees a crashed run left in cacheDir.
func sweepStaleTrees(cacheDir string) {
	ents, _ := os.ReadDir(cacheDir)
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "stagedlint-") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > staleTreeAge {
			_ = os.RemoveAll(filepath.Join(cacheDir, e.Name()))
		}
	}
}

// copyTree is a variable so a test can prove the no-edits path never copies (F-0393).
var copyTree = linkTreeFiles

// stagedSubtrees are the folders of the backend a staged tree copies, beside
// project.json.
var stagedSubtrees = []string{"entities", "content", "events"}

// stagedLintRoot assembles a backend-shaped tree for linting local edits without
// touching the backend: it takes a copy of the cache clone's entities/, content/ and events/ (the
// pulled snapshot — entity STATE, markdown and the event log; every directory
// lint.RunConfig reads) into a temp dir, then overlays
// the staged .docs/ edits onto their content/ destinations (via the same
// collectChangedDocs→backendRel mapping push uses). lint.Run runs over this tree
// UNCHANGED, so the validation modes share the backend's single source of rules.
// The returned cleanup gives the tree back. No .git, no git calls, no writes to
// the cache clone — the validation never mutates the backend.
func stagedLintRoot(repoDir, projDir string, skipEmpty bool) (string, stagedEdits, func(), error) {
	docsDir := filepath.Join(projDir, ".docs")
	manifest, err := project.LoadManifest(projDir)
	if err != nil {
		return "", stagedEdits{}, nil, err
	}
	// Warnings about loose files are push's: discarded here, so they print once.
	docs, err := collectChangedDocs(repoDir, docsDir, manifest, io.Discard)
	if err != nil {
		return "", stagedEdits{}, nil, err
	}
	// Nothing edited: no tree to build (F-0393). Frozen documents already
	// refused inside collectChangedDocs.
	if skipEmpty && len(docs) == 0 {
		return "", stagedEdits{base: repoDir}, func() {}, nil
	}
	root, cleanup, err := stagedTree(repoDir)
	if err != nil {
		return "", stagedEdits{}, nil, err
	}
	// project.json carries the docs language: without it the staged tree reads
	// as pt-BR whatever the project is.
	if data, err := os.ReadFile(filepath.Join(repoDir, "project.json")); err == nil {
		if err := os.WriteFile(filepath.Join(root, "project.json"), data, 0o644); err != nil {
			cleanup()
			return "", stagedEdits{}, nil, err
		}
	}
	edits := stagedEdits{count: len(docs), base: repoDir}
	for _, d := range docs {
		if d.refused != nil { // no bytes to overlay: the caller decides
			edits.refused = cmp.Or(edits.refused, d.refused)
			continue
		}
		dst := filepath.Join(root, filepath.FromSlash(d.backendRel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			cleanup()
			return "", stagedEdits{}, nil, err
		}
		// dst may be a hard link to the clone's file: drop the link, never write through it.
		if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
			cleanup()
			return "", stagedEdits{}, nil, err
		}
		if err := cmp.Or(os.WriteFile(dst, d.body, 0o644), os.Chtimes(dst, time.Time{}, editTime(d.body))); err != nil {
			cleanup()
			return "", stagedEdits{}, nil, err
		}
	}
	return root, edits, cleanup, nil
}

// editTime is a file time made from the text alone: the same edit has the same
// one on every call, and so is not read again (F-0822).
func editTime(body []byte) time.Time {
	sum := sha256.Sum256(body)
	// past 1970, before 2038 and in steps of 100 ns: what every file system keeps
	return time.Unix(int64(binary.BigEndian.Uint32(sum[:])>>1), int64(binary.BigEndian.Uint32(sum[4:])%1e7)*100)
}

// stagedTree is the base the edits are laid over: the kept copy (F-0805), or,
// when another check holds it or it cannot be trusted, a tree of links of its
// own. cleanup gives back the one and removes the other.
func stagedTree(repoDir string) (root string, cleanup func(), err error) {
	sweepStaleTrees(filepath.Dir(repoDir))
	if root, release, err := keptTree(repoDir); err == nil {
		return root, release, nil
	}
	return linkedTree(repoDir)
}

// linkedTree is a new tree of links to the clone, for one check (F-0404).
func linkedTree(repoDir string) (root string, cleanup func(), err error) {
	// Beside the clone, same volume, so hard links work (F-0404); os.TempDir
	// only when the cache dir is not writable.
	root, err = os.MkdirTemp(filepath.Dir(repoDir), "stagedlint-")
	if err != nil {
		root, err = os.MkdirTemp("", "cerne-stagedlint-")
	}
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(root) }
	for _, sub := range stagedSubtrees {
		if err := copyTree(filepath.Join(repoDir, sub), filepath.Join(root, sub)); err != nil {
			cleanup()
			return "", nil, err
		}
	}
	return root, cleanup, nil
}

// stagedEdits describes the local edits (F-0382): how many documents differ
// from the manifest (the push edit set) and the pulled snapshot they are
// compared against.
type stagedEdits struct {
	count int
	base  string
	// refused is the first image the backend does not take (F-0760): lint
	// --staged fails on it; a push refused it already, or does not send it.
	refused error
}

// findingKey identifies a finding across the two lint runs: the line is left
// out because an edit shifts it.
func findingKey(f lint.Finding) string {
	return f.Rule + "\x00" + f.Entity + "\x00" + f.File + "\x00" + f.Detail
}

// diffFindings compares the staged lint with the base lint (the snapshot
// without the edits): added are the edit's findings, kept the old debt, and
// fixed counts the base findings the edit cleared.
func diffFindings(staged, base []lint.Finding) (added, kept []lint.Finding, fixed int) {
	left := map[string]int{}
	for _, f := range base {
		left[findingKey(f)]++
	}
	for _, f := range staged {
		if k := findingKey(f); left[k] > 0 {
			left[k]--
			kept = append(kept, f)
		} else {
			added = append(added, f)
		}
	}
	for _, n := range left {
		fixed += n
	}
	return added, kept, fixed
}

// linkTreeFiles recursively mirrors the directory src into dst, hard-linking
// each file and copying it when the link fails (another volume, a filesystem
// without links). The linked tree is read-only for the caller: an edit must
// os.Remove the destination first. A missing src is a no-op (a snapshot may lack a subdir, e.g. no content/ yet).
func linkTreeFiles(src, dst string) error {
	info, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if linkFile(p, target) == nil {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
