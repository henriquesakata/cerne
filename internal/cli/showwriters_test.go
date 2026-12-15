package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0621 crit. 3, 4: show prints who wrote a note, a runbook or a decision —
// the first writer and, when another wrote last, the last edit — and --json
// carries the writes with the session; an entity from before the stamp gets no
// line and an empty list.
func TestShowEntityWriters(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	now := time.Now()
	n := store.Note{ID: "N-0090", Title: "Nota com autor", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}
	rb := store.Runbook{ID: "RB-0090", Title: "Runbook com autor", State: domain.RunbookActive, CreatedAt: now, UpdatedAt: now}
	d := store.Decision{ID: "D-0090", Title: "Decisão com autor", State: domain.DecisionActive, CreatedAt: now, UpdatedAt: now}
	for _, err := range []error{store.SaveNote(repoDir, n), store.SaveRunbook(repoDir, rb), store.SaveDecision(repoDir, d)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	day := func(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC) }
	// The first writer on the 2nd, another model's edit on the 4th.
	evs := []domain.Event{
		{ID: "w1", At: day(2), EntityID: n.ID, Type: "note.created", Payload: map[string]string{"provider": "anthropic", "model": "claude-opus-5-5", "source": "transcript", "session": "sess-a"}},
		{ID: "w2", At: day(4), EntityID: n.ID, Type: "note.edited", Payload: map[string]string{"provider": "openai", "model": "gpt-x", "source": "declared", "session": "sess-b"}},
		{ID: "w3", At: day(3), EntityID: rb.ID, Type: "runbook.created", Payload: map[string]string{"source": "human"}},
		{ID: "w4", At: day(3), EntityID: d.ID, Type: "decision.created", Payload: map[string]string{"provider": "openai", "model": "gpt-x", "source": "declared", "session": "sess-c"}},
	}
	for _, ev := range evs {
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	for id, want := range map[string]string{
		n.ID: "written by anthropic/claude-opus-5-5 on 2026-11-02; last edit openai/gpt-x on 2026-11-04\n",
		d.ID: "written by openai/gpt-x on 2026-11-03\n",
	} {
		out, err := execCerne(t, "show", id, "--dir", projDir)
		if err != nil {
			t.Fatalf("show %s: %v\n%s", id, err, out)
		}
		if !strings.Contains(out, want) {
			t.Errorf("show %s missing %q:\n%s", id, want, out)
		}
	}
	// A human's line carries no model.
	if out, _ := execCerne(t, "show", rb.ID, "--dir", projDir); !strings.Contains(out, "written by human on ") {
		t.Errorf("show %s:\n%s", rb.ID, out)
	}

	js, err := execCerne(t, "show", n.ID, "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Writes []struct{ Provider, Model, Session string } `json:"writes"`
	}
	if err := json.Unmarshal([]byte(js), &got); err != nil {
		t.Fatal(err)
	}
	var sessions []string
	for _, w := range got.Writes {
		sessions = append(sessions, w.Session)
	}
	if strings.Join(sessions, ",") != "sess-a,sess-b" {
		t.Errorf("json sessions = %v, want sess-a then sess-b", sessions)
	}
}

// F-0621 crit. 4: an entity whose events carry no source prints no line and
// has "writes": [] in --json, never null or missing.
func TestShowEntityWithoutWriters(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	bare := store.Note{ID: "N-0099", Title: "Nota nua", State: domain.NoteActive, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := store.SaveNote(repoDir, bare); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent("N-0099", "note.created", map[string]string{"title": "Nota nua"}, "agent:m")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	out, err := execCerne(t, "show", "N-0099", "--dir", projDir)
	if err != nil || strings.Contains(out, "written by") {
		t.Fatalf("show (%v):\n%s", err, out)
	}
	js, err := execCerne(t, "show", "N-0099", "--json", "--dir", projDir)
	if err != nil || !strings.Contains(js, `"writes": []`) && !strings.Contains(js, `"writes":[]`) {
		t.Fatalf("json (%v) lacks an empty writes:\n%s", err, js)
	}
}
