package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// SetNoteQuestions replaces the questions of each active note in byID (F-0742)
// in one commit; an empty list clears them. Every note and every question is
// checked before the first write. It returns the ids that changed: none means
// no commit. Appends note.questions per changed note.
func SetNoteQuestions(repoDir, projDir string, byID map[string][]string) ([]string, error) {
	ids := slices.Sorted(maps.Keys(byID))
	norm := map[string][]string{}
	for _, id := range ids {
		qs, err := domain.NormalizeQuestions(byID[id])
		if err != nil {
			return nil, fmt.Errorf("note %s: %w", id, err)
		}
		norm[id] = qs
	}
	var changed []string
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		changed = nil
		var notes []store.Note
		for _, id := range ids {
			n, err := store.LoadNote(repoDir, id)
			if errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("note %s not found in backend: %w", id, store.ErrNotFound)
			}
			if err != nil {
				return "", err
			}
			if n.State != domain.NoteActive {
				return "", fmt.Errorf("%w: note %s is %s — questions only apply to an active note", ErrNoteNotActive, id, n.State)
			}
			if !slices.Equal(n.Questions, norm[id]) {
				notes = append(notes, n)
			}
		}
		for _, n := range notes {
			n.Questions, n.UpdatedAt = norm[n.ID], time.Now().UTC()
			if err := store.SaveNote(repoDir, n); err != nil {
				return "", err
			}
			ev := domain.NewEvent(n.ID, "note.questions", map[string]string{"questions": strings.Join(n.Questions, "\n")}, EventActor())
			if err := store.AppendEvent(repoDir, ev); err != nil {
				return "", err
			}
			changed = append(changed, n.ID)
		}
		if len(changed) > 3 {
			return fmt.Sprintf("cerne: questions on %d notes\n\n%s", len(changed), strings.Join(changed, ", ")), nil
		}
		return fmt.Sprintf("cerne: questions %s", strings.Join(changed, ", ")), nil
	})
	if err != nil && !errors.Is(err, gitback.ErrNothingToCommit) {
		return nil, err
	}
	return changed, nil
}
