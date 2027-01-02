package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// queueNotes are active notes, n of them with no condition.
func queueNotes(ids ...string) []store.Note {
	var out []store.Note
	for _, id := range ids {
		out = append(out, store.Note{ID: id, Title: "Title " + id, Reason: "body of " + id, Gist: "g", State: domain.NoteActive, CreatedAt: dueT0})
	}
	return out
}

func dueRead(t *testing.T, repo, proj, cache string) []string {
	t.Helper()
	pass, _, _ := dueBuild(t, repo, proj, cache)
	if pass.PartNotes == nil {
		return nil
	}
	return pass.PartNotes[0]
}

// F-0820 crit. 1: fewer than 15 with a signal are filled up with the notes that
// have no condition; about: alone is none.
func TestDueFillsWithNotesWithoutCondition(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	notes := queueNotes("N-0001", "N-0002", "N-0003", "N-0004")
	notes[1].When = []string{"about:jira"}
	notes[2].When = []string{"edit:a.go"}
	notes[3].State = domain.NoteSuperseded
	seedNotes(t, repo, proj, notes...)
	if got := dueRead(t, repo, proj, cache); !slices.Equal(slices.Sorted(slices.Values(got)), []string{"N-0001", "N-0002"}) {
		t.Fatalf("read %v, want the two without a condition", got)
	}

	repo, proj, cache = notesProject(t, nil)
	var ids []string
	for i := range 17 {
		ids = append(ids, fmt.Sprintf("N-%04d", i+1))
	}
	seedNotes(t, repo, proj, queueNotes(ids...)...)
	if pass, _, waiting := dueBuild(t, repo, proj, cache); len(pass.Hashes) != 15 || waiting != 2 {
		t.Fatalf("%d notes, %d waiting; want 15 and 2", len(pass.Hashes), waiting)
	}
}

// F-0820 crit. 2: what takes a note out of the queue and what does not.
func TestConditionQueueLeaves(t *testing.T) {
	ids := []string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006", "N-0007", "N-0008"}
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	notes := queueNotes(ids...)
	notes[4].Components = []string{"cli"}
	seedNotes(t, repo, proj, notes...)
	pass, _, _ := dueBuild(t, repo, proj, cache)
	// A person refused this same proposal of N-0003 before.
	when := []string{"edit:a.go"}
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		return "cerne: seed queue", store.SaveDreamProposals(repo, []store.DreamProposal{{N: 1, Kind: dreamKindTrigger, Scope: "project", From: store.DreamFromNotes, Status: store.DreamRejected,
			Target: "N-0003", NewWhen: &when, NoteHashes: map[string]string{"N-0003": pass.Hashes["N-0003"]}, Sessions: []string{}, Excerpts: []store.DreamExcerpt{}}})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[
		{"kind":"trigger","target":"N-0001","when":["edit:a.go"],"reason":"r"},
		{"kind":"left_out","target":"N-0002","text":"N-0002: seen","reason":"no moment fits"},
		{"kind":"trigger","target":"N-0003","when":["edit:a.go"],"reason":"r"},
		{"kind":"trigger","target":"N-0004","when":["edit:none/**"],"reason":"r"},
		{"kind":"trigger","target":"N-0005","components":["cli","cli"],"reason":"r"},
		{"kind":"trigger","target":"N-0006","when":["about:jira"],"reason":"r"},
		{"kind":"left_out","target":"N-0007","text":"N-0007: seen","reason":""}]`), DreamRun{}, pass.At); err != nil {
		t.Fatal(err)
	}
	// The components of N-0005 change by hand.
	dueSeed(t, repo, proj, dreamEv(pass.At.Add(time.Second), "N-0005", "note.retagged", map[string]string{"components": "app", "components_before": "cli"}))
	// N-0001 waits for a person: reject it, and it stays out all the same.
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		q, err := store.LoadDreamProposals(repo)
		for i := range q {
			if q[i].Status == store.DreamOpen {
				q[i].Status = store.DreamRejected
			}
		}
		if err != nil {
			return "", err
		}
		return "cerne: reject all", store.SaveDreamProposals(repo, q)
	}); err != nil {
		t.Fatal(err)
	}
	// N-0008 gets an about: by hand, which is no condition.
	if _, err := SetNoteWhen(repo, proj, "N-0008", []string{"about:jira"}); err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(slices.Values(dueRead(t, repo, proj, cache)))
	if want := []string{"N-0004", "N-0005", "N-0006", "N-0007", "N-0008"}; !slices.Equal(got, want) {
		t.Fatalf("queue = %v, want %v", got, want)
	}
}

// F-0820 crit. 2: a whole pass answers every note of a collected part; an event
// of the short pass without what was answered, and a pass that does not say
// which notes it read, answer none.
func TestConditionQueueOfOldEvents(t *testing.T) {
	notes := queueNotes("N-0001", "N-0002")
	for name, tc := range map[string]struct {
		payload map[string]string
		want    int
	}{
		"whole pass":           {map[string]string{"parts": "2", "answered": "1", "notes_read": "N-0001"}, 1},
		"short, older":         {map[string]string{"due": "true", "parts": "1", "answered": "1", "notes_read": "N-0001"}, 2},
		"short":                {map[string]string{"due": "true", "notes_read": "N-0001,N-0002", "notes_answered": "N-0002"}, 1},
		"before F-0801":        {map[string]string{"parts": "1", "answered": "1"}, 2},
		"whole, nothing known": {map[string]string{"notes_read": ""}, 2},
	} {
		got := lint.ConditionQueue(notes, nil, []domain.Event{dreamEv(dueT0, "dream", "dream.notes_ingested", tc.payload)})
		if len(got) != tc.want {
			t.Errorf("%s: %d wait, want %d", name, len(got), tc.want)
		}
	}
}

// F-0820 crit. 3: signals first; then the notes that reached more cards, by the
// record of the complete; then the components with more cards; then the newest.
func TestConditionQueueOrder(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	notes := queueNotes("N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006", "N-0007", "N-0008")
	notes[2].Components = []string{"cli"}
	notes[3].CreatedAt = dueT0.Add(time.Hour)
	notes[4].CreatedAt = dueT0
	// Tied in all but the date, which follows neither order of the ids.
	for i, hours := range []int{4, 2, 3} {
		notes[5+i].CreatedAt = dueT0.Add(time.Duration(hours) * time.Hour)
	}
	seedNotes(t, repo, proj, notes...)
	usage := func(card string, ids ...string) domain.Event {
		u := CardUsage{V: 1}
		for _, id := range ids {
			u.Shown = append(u.Shown, CardNote{ID: id})
		}
		raw, _ := json.Marshal(u)
		return dreamEv(dueDay(1), card, domain.EventCardUsage, map[string]string{"record": string(raw)})
	}
	dueSeed(t, repo, proj, usage("F-0001", "N-0002"), usage("F-0002", "N-0002"), usage("F-0003", "N-0001"),
		dueAnswer(1, "F-0004", "noise", "N-0005", "link"), dueAnswer(1, "F-0005", "noise", "N-0005", "link"))
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		return "cerne: seed card", store.SaveFeature(repo, store.Feature{ID: "F-0009", Title: "card", State: domain.StateDone, Components: []string{"cli"}})
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{"N-0005", "N-0002", "N-0001", "N-0003", "N-0006", "N-0008", "N-0007", "N-0004"}
	if got := dueRead(t, repo, proj, cache); !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	// What this machine delivered does not change the order.
	recordNoteLines(filepath.Join(cache, deliveryFile), dueDay(2), DeliveryEdit, "a.go", "s", "", []string{"N-0004", "N-0004"}, nil, nil, false)
	if got := dueRead(t, repo, proj, cache); !slices.Equal(got, want) {
		t.Fatalf("with a local log: %v", got)
	}
}

// F-0820 crit. 4: right after the ingest the next ones come, with nothing
// decided yet.
func TestConditionQueueGoesOn(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	var ids []string
	for i := range 20 {
		ids = append(ids, fmt.Sprintf("N-%04d", i+1))
	}
	seedNotes(t, repo, proj, queueNotes(ids...)...)
	answer := func(pass DreamNotesPass) {
		var raw []map[string]any
		for _, id := range pass.PartNotes[0] {
			raw = append(raw, map[string]any{"kind": "trigger", "target": id, "when": []string{"edit:a.go"}, "reason": "r"})
		}
		data, _ := json.Marshal(raw)
		if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, string(data)), DreamRun{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	first, _, _ := dueBuild(t, repo, proj, cache)
	answer(first)
	second, _, waiting := dueBuild(t, repo, proj, cache)
	if len(second.Hashes) != 5 || waiting != 0 {
		t.Fatalf("second pass: %d notes, %d waiting", len(second.Hashes), waiting)
	}
	answer(second)
	if third, _, _ := dueBuild(t, repo, proj, cache); len(third.Hashes) != 0 {
		t.Fatalf("third pass: %v", third.PartNotes)
	}
}
