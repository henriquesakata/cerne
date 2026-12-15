package app

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// newestEvent is the newest event of the backend at repoDir.
func newestEvent(t *testing.T, repoDir string) domain.Event {
	t.Helper()
	evs, err := store.ReadEvents(repoDir)
	if err != nil || len(evs) == 0 {
		t.Fatalf("events = %d (%v)", len(evs), err)
	}
	return evs[len(evs)-1]
}

// F-0621 crit. 2, 6, 7: the feature.doc_edited of an agent's write carries the
// session; a human's and the chat's carry none.
func TestDocEditedRecordsSession(t *testing.T) {
	authorEnv(t)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "sess-1")
	cacheDir := t.TempDir()
	repoDir := cacheDir + "/repo"
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "x", State: domain.StateApproved, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	agent := DocAuthor{Provider: "openai", Model: "gpt-x", Source: "declared"}
	cases := []struct {
		name, origin string
		by           DocAuthor
		want         string
	}{
		{"agent", "", agent, "sess-1"},
		{"human", "", HumanAuthor(), ""},
		{"chat", "chat", DocAuthor{Provider: "claude-cli", Source: "llm-config"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CERNE_ORIGIN", tc.origin)
			if err := RecordDocWrite(repoDir, "F-0001", "spec", tc.by); err != nil {
				t.Fatal(err)
			}
			if got := newestEvent(t, repoDir).Payload["session"]; got != tc.want {
				t.Fatalf("session = %q, want %q", got, tc.want)
			}
		})
	}
}

// F-0621 crit. 1, 6, 7: every write of a note, runbook or decision records the
// author and the session in its event, and no body carries the session id.
func TestNoteRunbookDecisionWritesRecordAuthor(t *testing.T) {
	authorEnv(t)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "sess-1")
	t.Setenv("CERNE_PROVIDER", "openai")
	t.Setenv("CERNE_MODEL", "gpt-x")
	repoDir, projDir, _ := newFeatureBackend(t)

	check := func(op string, ev domain.Event) {
		t.Helper()
		p := ev.Payload
		if p["provider"] != "openai" || p["model"] != "gpt-x" || p["source"] != "declared" || p["session"] != "sess-1" {
			t.Errorf("%s: %s payload = %v, want openai/gpt-x declared in sess-1", op, ev.Type, p)
		}
	}
	n, err := CreateNote(repoDir, projDir, "Primeira nota", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	check("note new", newestEvent(t, repoDir))
	rb, err := CreateRunbook(repoDir, projDir, "Runbook um", "corpo")
	if err != nil {
		t.Fatal(err)
	}
	check("runbook new", newestEvent(t, repoDir))
	d, err := CreateDecision(repoDir, projDir, "Decisão um", "corpo", nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	check("decision new", newestEvent(t, repoDir))
	for _, id := range []string{n.ID, rb.ID, d.ID} {
		if _, err := AddErrata(repoDir, projDir, id, "Correção.", EventActor()); err != nil {
			t.Fatal(err)
		}
		check("errata "+id, newestEvent(t, repoDir))
	}
	_, succ, err := SupersedeNoteWithContent(repoDir, projDir, n.ID, "", "Corpo corrigido.\n", "", "corrigida")
	if err != nil {
		t.Fatal(err)
	}
	evs, _ := store.ReadEvents(repoDir)
	for _, ev := range evs {
		if ev.Type == "note.created" && ev.EntityID == succ.ID {
			check("supersede", ev)
		}
	}
	m1, _ := CreateNote(repoDir, projDir, "Merge um", "corpo", nil, nil, nil, nil, "", nil, false, false)
	m2, _ := CreateNote(repoDir, projDir, "Merge dois", "corpo", nil, nil, nil, nil, "", nil, false, false)
	_, merged, err := MergeNotes(repoDir, projDir, []string{m1.ID, m2.ID}, "Fundida", "Corpo fundido.\n", "", "juntar", false)
	if err != nil {
		t.Fatal(err)
	}
	evs, _ = store.ReadEvents(repoDir)
	for _, ev := range evs {
		if ev.Type == "note.created" && ev.EntityID == merged.ID {
			check("merge", ev)
		}
	}
	for _, body := range []string{mustNoteBody(t, repoDir, succ.ID), mustNoteBody(t, repoDir, merged.ID)} {
		if strings.Contains(body, "sess-1") {
			t.Errorf("body carries the session id: %q", body)
		}
	}

	// A human writes with no model and no session.
	t.Setenv("CERNE_ACTOR", "")
	if _, err := CreateRunbook(repoDir, projDir, "Runbook humano", "corpo"); err != nil {
		t.Fatal(err)
	}
	if p := newestEvent(t, repoDir).Payload; p["source"] != "human" || p["model"] != "" || p["session"] != "" {
		t.Errorf("human payload = %v, want source human, no model, no session", p)
	}
}

func mustNoteBody(t *testing.T, repoDir, id string) string {
	t.Helper()
	b, err := store.LoadNoteContent(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
