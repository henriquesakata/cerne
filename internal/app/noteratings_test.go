package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// used appends the record a complete of card wrote at +min: the notes it got.
func used(t *testing.T, repo, card string, min int, notes ...string) {
	t.Helper()
	u := CardUsage{V: 1}
	for _, n := range notes {
		u.Shown = append(u.Shown, CardNote{ID: n, Times: 1})
	}
	raw, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent(card, domain.EventCardUsage, map[string]string{"record": string(raw)}, "agent")
	ev.At = ccAt(min)
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

func rating(t *testing.T, repo, note string) noteRating {
	t.Helper()
	all, err := noteRatings(repo, false)
	if err != nil {
		t.Fatal(err)
	}
	return all[note]
}

// F-0819 crit. 5: a help counts for good; noise and the deliveries nobody cites
// count since the note's last change.
func TestNoteRatings(t *testing.T) {
	_, repo := ctxCutFixture(t)
	answer(t, repo, "F-0101", 1, "N-0001", "N-0002")
	answer(t, repo, "F-0104", 2, "N-0001", "N-0002") // not delivered: counts for nothing
	answer(t, repo, "F-0102", 3, "", "N-0002")
	for i, card := range []string{"F-0101", "F-0102", "F-0103", "F-0201"} {
		used(t, repo, card, 4+i, "N-0003", "N-0001")
	}
	answer(t, repo, "F-0103", 10, "N-0009", "") // it answered, and cited neither
	answer(t, repo, "F-0101", 11, "N-0001", "N-0002")
	answer(t, repo, "F-0102", 12, "", "N-0002")
	answer(t, repo, "F-0201", 13, "N-0009", "")
	if got := rating(t, repo, "N-0001"); got.Helped != 1 || len(got.Noise) != 0 || got.Uncited != 3 {
		t.Errorf("N-0001 = %+v", got)
	}
	if got := rating(t, repo, "N-0002"); !slices.Equal(got.Noise, []string{"F-0101", "F-0102"}) || !got.rejected() {
		t.Errorf("N-0002 = %+v", got)
	}
	if got := rating(t, repo, "N-0003"); got.Uncited != 4 || got.Helped != 0 {
		t.Errorf("N-0003 = %+v", got)
	}
	noteChanged(t, repo, "N-0001", "note.edited", 20, nil)
	noteChanged(t, repo, "N-0002", "note.edited", 20, nil)
	noteChanged(t, repo, "N-0003", "note.edited", 5, nil)
	if got := rating(t, repo, "N-0001"); got.Helped != 1 || got.Uncited != 0 {
		t.Errorf("N-0001 after the change = %+v", got)
	}
	if got := rating(t, repo, "N-0002"); len(got.Noise) != 0 {
		t.Errorf("N-0002 after the change = %+v", got)
	}
	if got := rating(t, repo, "N-0003"); got.Uncited != 2 { // F-0103 and F-0201 got it later
		t.Errorf("N-0003 after the change = %+v", got)
	}
}

// F-0819 crit. 6: what cannot be read is an error, and rows 6 and 8 then hold
// nothing; a saved count is kept by the backend's commit, in a file of its own.
func TestNoteRatingsCacheAndErrors(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	answer(t, repo, "F-0101", 1, "N-0001", "")
	if _, err := noteRatings(repo, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, "rejected-notes.json")); err == nil {
		t.Error("wrote the file an installed cerne reads")
	}
	if err := os.WriteFile(filepath.Join(repo, "events", "9999-99.ndjson"), []byte("{\"type\":\"feature.note_feedback\",\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := noteRatings(repo, false); err == nil {
		t.Error("a broken log counted")
	}
}
