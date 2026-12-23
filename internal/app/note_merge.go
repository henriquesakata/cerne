package app

import (
	"fmt"
	"slices"

	"github.com/henriquesakata/cerne/internal/store"
)

// MergeNotes supersedes every note in ids by one new, active note in one
// commit (F-0574): the body is the caller's, the tags, triggers and forbidden
// words are the union of the old notes', and what informs an old note informs
// the successor. Title and gist follow SupersedeNoteWithContent; force lets a similar live
// note through the duplicate guard.
func MergeNotes(repoDir, projDir string, ids []string, title, body, gist, reason string, force bool) ([]NoteOutcome, store.Note, error) {
	return mergeNotes(repoDir, projDir, ids, title, body, gist, reason, force, nil, nil, false)
}

// mergeNotes is MergeNotes with link: ids the successor also informs, in the
// same commit; check is transitionNote's.
func mergeNotes(repoDir, projDir string, ids []string, title, body, gist, reason string, force bool, link []string, check func() error, dry bool) ([]NoteOutcome, store.Note, error) {
	if len(ids) < 2 {
		return nil, store.Note{}, fmt.Errorf("merge needs at least two notes")
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return nil, store.Note{}, fmt.Errorf("note %s is listed twice", id)
		}
	}
	return supersedeNotes(repoDir, projDir, ids, title, body, gist, reason, true, force, link, check, dry)
}
