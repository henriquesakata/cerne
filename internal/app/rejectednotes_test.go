package app

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// noteChanged appends a change event of a note at +min.
func noteChanged(t *testing.T, repo, note, eventType string, min int, payload map[string]string) {
	t.Helper()
	ev := domain.NewEvent(note, eventType, payload, "agent")
	ev.At = ccAt(min)
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

func wantRejectedNotes(t *testing.T, repo string, want ...string) {
	t.Helper()
	got := slices.Sorted(maps.Keys(RejectedNotes(repo, nil, nil)))
	if !slices.Equal(got, want) {
		t.Fatalf("rejected = %v, want %v", got, want)
	}
}

// F-0815 crit. 1
func TestRejectedNotesNeedTwoDeliveredCards(t *testing.T) {
	_, repo := ctxCutFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001,N-0002,N-0003")
	answer(t, repo, "F-0101", 2, "", "N-0001,N-0002,N-0003") // the same card twice counts once
	wantRejectedNotes(t, repo)
	answer(t, repo, "F-0104", 3, "", "N-0001") // not delivered: does not count
	wantRejectedNotes(t, repo)
	answer(t, repo, "F-0102", 4, "", "N-0001,N-0002")
	wantRejectedNotes(t, repo, "N-0001", "N-0002")
	answer(t, repo, "F-0102", 5, "", "N-0001") // N-0002: that card's answer no longer says noise
	wantRejectedNotes(t, repo, "N-0001")
	if got, want := RejectedNotes(repo, []string{"N-0001", "N-0004"}, nil), []string{"F-0101", "F-0102"}; len(got) != 1 || !slices.Equal(got["N-0001"], want) {
		t.Fatalf("by card = %v, want N-0001: %v", got, want)
	}
	if got := RejectedNotes(repo, []string{"N-0004"}, nil); len(got) != 0 {
		t.Fatalf("not asked about = %v", got)
	}
}

// F-0815 crit. 2
func TestRejectedNotesCountAgainAfterAChange(t *testing.T) {
	for _, ev := range []string{"note.edited", "note.gist", "note.when", "note.retagged"} {
		_, repo := ctxCutFixture(t)
		answer(t, repo, "F-0101", 1, "", "N-0001")
		noteChanged(t, repo, "N-0001", ev, 2, nil)
		answer(t, repo, "F-0102", 3, "", "N-0001")
		wantRejectedNotes(t, repo) // one noise since the change
		answer(t, repo, "F-0103", 4, "", "N-0001")
		wantRejectedNotes(t, repo, "N-0001")
		noteChanged(t, repo, "N-0001", ev, 5, nil)
		wantRejectedNotes(t, repo)
	}
	// What is not a change of the note: the count goes on.
	for _, ev := range []string{"errata.added", "note.linked", "note.kept", "note.candidate", "note.forbid"} {
		_, repo := ctxCutFixture(t)
		answer(t, repo, "F-0101", 1, "", "N-0001")
		noteChanged(t, repo, "N-0001", ev, 2, nil)
		answer(t, repo, "F-0102", 3, "", "N-0001")
		wantRejectedNotes(t, repo, "N-0001")
	}
	// A retag of the facets alone changes no component.
	_, repo := ctxCutFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001")
	answer(t, repo, "F-0102", 2, "", "N-0001")
	noteChanged(t, repo, "N-0001", "note.retagged", 3, map[string]string{"facets": "infra", "components": "a", "components_before": "a"})
	wantRejectedNotes(t, repo, "N-0001")
}

// F-0815 crit. 3
func TestRejectedNotesOneHelpFrees(t *testing.T) {
	_, repo := ctxCutFixture(t)
	answer(t, repo, "F-0101", 1, "N-0001", "") // older than every noise, and before a change
	noteChanged(t, repo, "N-0001", "note.edited", 2, nil)
	answer(t, repo, "F-0102", 3, "", "N-0001")
	answer(t, repo, "F-0103", 4, "", "N-0001")
	wantRejectedNotes(t, repo)
	answer(t, repo, "F-0101", 5, "", "") // that card no longer says it helped
	wantRejectedNotes(t, repo, "N-0001")
	answer(t, repo, "F-0104", 6, "N-0001", "") // a card not delivered yet frees nothing
	wantRejectedNotes(t, repo, "N-0001")
	answer(t, repo, "F-0201", 7, "N-0001", "")
	wantRejectedNotes(t, repo)
}

// The always note, the glossary note and what the card or its
// epic links are offered as today.
// F-0815 crit. 5
func TestRejectedNotesKeepWhatIsAlwaysOffered(t *testing.T) {
	_, repo := ctxCutFixture(t)
	for id, n := range map[string]store.Note{
		"N-0001": {When: []string{domain.TriggerAlways}},
		"N-0002": {Components: []string{domain.GlossaryComponent}},
		"N-0003": {Informs: []string{"F-0004"}},
		"N-0004": {Informs: []string{"E-0001"}},
		"N-0005": {State: domain.NoteSuperseded},
		"N-0006": {},
	} {
		n.ID, n.Title, n.CreatedAt, n.UpdatedAt = id, id, ccT0, ccT0
		if n.State == "" {
			n.State = domain.NoteActive
		}
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	const all = "N-0001,N-0002,N-0003,N-0004,N-0005,N-0006"
	answer(t, repo, "F-0101", 1, "", all)
	answer(t, repo, "F-0102", 2, "", all)
	wantRejectedNotes(t, repo, "N-0003", "N-0004", "N-0006")
	got := RejectedNotes(repo, nil, func() string { return "F-0004" }) // under E-0001
	if ids := slices.Sorted(maps.Keys(got)); !slices.Equal(ids, []string{"N-0006"}) {
		t.Fatalf("on F-0004 = %v, want N-0006", ids)
	}
}

// F-0815 crit. 9
func TestRejectedNotesUnreadableRejectNothing(t *testing.T) {
	cache, repo := ctxCutFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001")
	answer(t, repo, "F-0102", 2, "", "N-0001")
	wantRejectedNotes(t, repo, "N-0001")
	if err := os.WriteFile(filepath.Join(repo, "events", "9999-99.ndjson"), []byte(`{"type":"note.edited",`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRejectedNotes(t, repo)
	if got := PackNoteCut(cache, repo, "F-0009", nil, ccAt(100)).Rejected; len(got) != 0 {
		t.Fatalf("pack = %v", got)
	}
}
