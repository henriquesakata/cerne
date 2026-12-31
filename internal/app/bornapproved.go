package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// bornMark is the backend file of a card born approved (B-0192): the card owes
// an approved copy of the first real text of its spec. A file of its own, not
// an entity field: an older cerne that rewrites the entity cannot drop it. A
// card registered before it has none and waits for its next approval.
func bornMark(repoDir, id string) string {
	return filepath.Join(filepath.Dir(store.ApprovedSpecPath(repoDir, id)), "born")
}

// markBornApproved writes the mark, committed with the registration.
func markBornApproved(repoDir, id string) error {
	if err := os.MkdirAll(filepath.Dir(bornMark(repoDir, id)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(bornMark(repoDir, id), nil, 0o644)
}

// mutationChanges is what a mutation run on the tree at ranOn sends: what it
// wrote in the clone, plus the approved copies it and callerChanges owe, so
// each lands in the commit of its spec. Every write of a spec passes here.
func mutationChanges(repoDir, ranOn string, callerChanges []FileChange) ([]FileChange, error) {
	changes, err := captureChanges(repoDir)
	if err != nil {
		return nil, err
	}
	for _, ch := range slices.Concat(callerChanges, changes) {
		id, doc, ok := pushedFeatureDoc(ch)
		if !ok || doc != "spec" || !doccheck.HasRealContent(ch.Content) {
			continue
		}
		owed, err := owesBirthCopy(repoDir, ranOn, id, ch.Path)
		if err != nil {
			return nil, err
		}
		if owed {
			changes = append(changes, FileChange{Path: "content/approved/" + id + "/spec.md", Content: ch.Content})
		}
	}
	return changes, nil
}

// owesBirthCopy reports that the spec being written at path is the first real
// text of a card born approved that still is: it has the mark and no copy, it
// was not sent back to candidate, and the spec at ranOn was still a seed (or
// absent) — text an older cerne wrote over the seed is not taken as approved.
func owesBirthCopy(repoDir, ranOn, id, path string) (bool, error) {
	if _, err := os.Stat(bornMark(repoDir, id)); err != nil {
		return false, ignoreNotExist(err)
	}
	if _, err := os.Stat(store.ApprovedSpecPath(repoDir, id)); !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil || f.State == domain.StateCandidate {
		return false, err
	}
	if ranOn == "" {
		return true, nil
	}
	before, _, err := gitback.FileBlobAt(repoDir, ranOn, path)
	return err == nil && !doccheck.HasRealContent(before), err
}

func ignoreNotExist(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
