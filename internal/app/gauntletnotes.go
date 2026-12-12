package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// Refusals of RecordPass: each one writes nothing.
var (
	ErrPassNotesEmpty = errors.New("the pass notes are empty")
	ErrNoPassToAmend  = errors.New("no pass recorded to amend")
)

// RecordPass records the next pass of feature id (F-0594) in the backend and
// syncs it at once: the number is the last plus one, from 1. With amend it
// replaces the notes and head of the last pass instead. A feature that is not
// live refuses like any document write (CheckDocWritable).
func RecordPass(repoDir, projDir, id, notes, head string, amend bool, now time.Time) (store.GauntletPass, error) {
	var rec store.GauntletPass
	if strings.TrimSpace(notes) == "" {
		return rec, fmt.Errorf("%s: %w", id, ErrPassNotesEmpty)
	}
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if _, err := CheckDocWritable(repoDir, id, "spec"); err != nil {
			return "", err
		}
		h, err := store.LoadGauntlet(repoDir, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
		h.ID = id
		rec = store.GauntletPass{N: len(h.Passes) + 1, Head: head, At: now.UTC().Format(time.RFC3339), Notes: notes}
		if amend {
			if len(h.Passes) == 0 {
				return "", fmt.Errorf("%s: %w", id, ErrNoPassToAmend)
			}
			rec.N, rec.At = len(h.Passes), h.Passes[len(h.Passes)-1].At
			h.Passes[len(h.Passes)-1] = rec
		} else {
			h.Passes = append(h.Passes, rec)
		}
		if err := store.SaveGauntlet(repoDir, h); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: gauntlet pass %d of %s", rec.N, id), nil
	})
	return rec, err
}
