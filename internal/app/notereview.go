package app

import "github.com/henriquesakata/cerne/internal/store"

// NoteUnreviewed reports whether note n still waits for a person (F-0622): an
// agent wrote it and no person kept it as it stands. A note from before the
// rule carries no ByAgent and is outside it. A read error leaves the note
// unmarked, never a broken hook (N-0021).
func NoteUnreviewed(repoDir string, n store.Note) bool {
	if !n.ByAgent {
		return false
	}
	if n.Review == nil || n.Review.Agent {
		return true
	}
	hash, err := store.ReviewContentHash(repoDir, "note", n.ID)
	return err == nil && hash != n.Review.ContentHash
}
