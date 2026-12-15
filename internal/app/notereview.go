package app

import (
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// NoteUnreviewedByID is NoteUnreviewed for the note with that id; an id that is
// not a readable note (a runbook, a failed read) is not unreviewed.
func NoteUnreviewedByID(repoDir, id string) bool {
	n, err := store.LoadNote(repoDir, id)
	return err == nil && NoteUnreviewed(repoDir, n)
}

// NoteUnreviewed reports whether note n still waits for a person (F-0622): an
// agent wrote it and no person kept it as it stands. Only an active note counts. A note from before the
// rule carries no ByAgent and is outside it. A read error leaves the note
// unmarked, never a broken hook (N-0021).
func NoteUnreviewed(repoDir string, n store.Note) bool {
	if !n.ByAgent || n.State != domain.NoteActive { // a superseded note is history: keep cannot clear it
		return false
	}
	if n.Review == nil || n.Review.Agent {
		return true
	}
	hash, err := store.ReviewContentHash(repoDir, "note", n.ID)
	return err == nil && hash != n.Review.ContentHash
}
