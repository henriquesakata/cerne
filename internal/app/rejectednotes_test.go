package app

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
	got := slices.Sorted(maps.Keys(RejectedNotes(repo, nil, nil, false)))
	if !slices.Equal(got, want) {
		t.Fatalf("rejected = %v, want %v", got, want)
	}
}

// rejectedFixture is ctxCutFixture with the project notes N-0001 to N-0006.
func rejectedFixture(t *testing.T) (cache, repo string) {
	t.Helper()
	cache, repo = ctxCutFixture(t)
	for _, id := range []string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006"} {
		seedInformingNote(t, repo, id, nil, domain.NoteActive, ccT0)
	}
	return cache, repo
}

// F-0815 crit. 1
func TestRejectedNotesNeedTwoDeliveredCards(t *testing.T) {
	_, repo := rejectedFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001,N-0002,N-0003")
	answer(t, repo, "F-0101", 2, "", "N-0001,N-0002,N-0003") // the same card twice counts once
	wantRejectedNotes(t, repo)
	answer(t, repo, "F-0104", 3, "", "N-0001") // not delivered: does not count
	wantRejectedNotes(t, repo)
	answer(t, repo, "F-0102", 4, "", "N-0001,N-0002")
	wantRejectedNotes(t, repo, "N-0001", "N-0002")
	answer(t, repo, "F-0102", 5, "", "N-0001") // N-0002: that card's answer no longer says noise
	wantRejectedNotes(t, repo, "N-0001")
	if got, want := RejectedNotes(repo, []string{"N-0001", "N-0004"}, nil, false), []string{"F-0101", "F-0102"}; len(got) != 1 || !slices.Equal(got["N-0001"], want) {
		t.Fatalf("by card = %v, want N-0001: %v", got, want)
	}
	if got := RejectedNotes(repo, []string{"N-0004"}, nil, false); len(got) != 0 {
		t.Fatalf("not asked about = %v", got)
	}
}

// F-0815 crit. 2
func TestRejectedNotesCountAgainAfterAChange(t *testing.T) {
	for _, ev := range []string{"note.edited", "note.content_edited", "note.gist", "note.when", "note.retagged"} {
		_, repo := rejectedFixture(t)
		answer(t, repo, "F-0101", 1, "", "N-0001")
		noteChanged(t, repo, "N-0001", ev, 2, nil)
		answer(t, repo, "F-0102", 3, "", "N-0001")
		wantRejectedNotes(t, repo) // one noise since the change
		answer(t, repo, "F-0103", 4, "", "N-0001")
		wantRejectedNotes(t, repo, "N-0001")
		noteChanged(t, repo, "N-0001", ev, 5, map[string]string{"components": "b"})
		wantRejectedNotes(t, repo)
	}
	// What is not a change of the note: the count goes on.
	for _, ev := range []string{"errata.added", "note.linked", "note.kept", "note.candidate", "note.forbid"} {
		_, repo := rejectedFixture(t)
		answer(t, repo, "F-0101", 1, "", "N-0001")
		noteChanged(t, repo, "N-0001", ev, 2, nil)
		answer(t, repo, "F-0102", 3, "", "N-0001")
		wantRejectedNotes(t, repo, "N-0001")
	}
	// A retag of the facets alone changes no component.
	_, repo := rejectedFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001")
	answer(t, repo, "F-0102", 2, "", "N-0001")
	noteChanged(t, repo, "N-0001", "note.retagged", 3, map[string]string{"facets": "infra", "components": "a", "components_before": "a"})
	wantRejectedNotes(t, repo, "N-0001")
	// Nor one an older cerne wrote, which the event before it tells.
	_, repo = rejectedFixture(t)
	noteChanged(t, repo, "N-0001", "note.retagged", 1, map[string]string{"components": "a"})
	answer(t, repo, "F-0101", 2, "", "N-0001")
	answer(t, repo, "F-0102", 3, "", "N-0001")
	noteChanged(t, repo, "N-0001", "note.retagged", 4, map[string]string{"facets": "infra", "components": "a"})
	wantRejectedNotes(t, repo, "N-0001")
}

// F-0815 crit. 3
func TestRejectedNotesOneHelpFrees(t *testing.T) {
	_, repo := rejectedFixture(t)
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
	_, repo := rejectedFixture(t)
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
	got := RejectedNotes(repo, nil, func() string { return "F-0004" }, false) // under E-0001
	if ids := slices.Sorted(maps.Keys(got)); !slices.Equal(ids, []string{"N-0006"}) {
		t.Fatalf("on F-0004 = %v, want N-0006", ids)
	}
	if got := RejectedNotes(repo, nil, func() string { return "F-9999" }, false); len(got) != 3 {
		t.Fatalf("on a card that is not there = %v, want the three", got)
	}
}

// F-0815 crit. 9
func TestRejectedNotesUnreadableRejectNothing(t *testing.T) {
	_, repo := rejectedFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001")
	answer(t, repo, "F-0102", 2, "", "N-0001")
	wantRejectedNotes(t, repo, "N-0001")
	if err := os.WriteFile(filepath.Join(repo, "events", "9999-99.ndjson"), []byte(`{"type":"note.edited",`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRejectedNotes(t, repo)
}

// A card that cannot be read may be the one the note helped.
func TestRejectedNotesUnreadableCardRejectsNothing(t *testing.T) {
	_, repo := rejectedFixture(t)
	answer(t, repo, "F-0101", 1, "", "N-0001")
	answer(t, repo, "F-0102", 2, "", "N-0001")
	answer(t, repo, "F-0103", 3, "N-0001", "")
	if err := os.WriteFile(filepath.Join(repo, "entities", "features", "F-0103.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRejectedNotes(t, repo)
}

// F-0815 crit. 10: a hook, a process per edit, reads the log once per commit of
// the backend; who only reads writes nothing.
func TestRejectedNotesKeptByCommit(t *testing.T) {
	_, repo := rejectedFixture(t)
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	commit := func() { t.Helper(); git("add", "-A"); git("commit", "-qm", "x") }
	answer(t, repo, "F-0101", 1, "", "N-0001")
	answer(t, repo, "F-0102", 2, "", "N-0001")
	commit()
	kept := filepath.Join(filepath.Dir(repo), rejectedFile)
	wantRejectedNotes(t, repo, "N-0001")
	if _, err := os.Stat(kept); !os.IsNotExist(err) {
		t.Fatalf("a read wrote %s: %v", kept, err)
	}
	RejectedNotes(repo, nil, nil, true)
	data, err := os.ReadFile(kept)
	if err != nil {
		t.Fatal(err)
	}
	// What is kept is what answers, until the backend moves.
	if err := os.WriteFile(kept, []byte(strings.Replace(string(data), "N-0001", "N-0002", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRejectedNotes(t, repo, "N-0002")
	// Another rule's count is not this one's.
	if err := os.WriteFile(kept, []byte(strings.NewReplacer("N-0001", "N-0002", `"key":"`, `"key":"0`).Replace(string(data))), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRejectedNotes(t, repo, "N-0001")
	// An answer another session wrote and never committed is not kept as the
	// commit's: the backend drops it when that write fails.
	answer(t, repo, "F-0103", 3, "N-0001", "")
	if err := os.Remove(kept); err != nil {
		t.Fatal(err)
	}
	RejectedNotes(repo, nil, nil, true)
	git("reset", "-q", "--hard")
	wantRejectedNotes(t, repo, "N-0001")
	answer(t, repo, "F-0103", 3, "N-0001", "")
	commit()
	wantRejectedNotes(t, repo)
	if err := os.WriteFile(kept, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantRejectedNotes(t, repo)
}
