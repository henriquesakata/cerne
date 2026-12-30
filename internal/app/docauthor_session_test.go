package app

import (
	"os"
	"path/filepath"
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
	rb, err := CreateRunbook(repoDir, projDir, "Runbook um", "corpo", nil, nil, false)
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
	if _, err := CreateRunbook(repoDir, projDir, "Runbook humano", "corpo", nil, nil, false); err != nil {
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

// F-0621 crit. 1: a push that changes the body of a note, runbook or decision
// records <kind>.edited with the author and the session; the same content
// records nothing.
func TestPushedEditsRecordAuthor(t *testing.T) {
	authorEnv(t)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "sess-1")
	t.Setenv("CERNE_PROVIDER", "openai")
	t.Setenv("CERNE_MODEL", "gpt-x")
	repoDir, projDir, _ := newFeatureBackend(t)
	n, err := CreateNote(repoDir, projDir, "Nota empurrada", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := CreateRunbook(repoDir, projDir, "Runbook empurrado", "corpo", nil, nil, false)
	d, _ := CreateDecision(repoDir, projDir, "Decisão empurrada", "corpo", nil, nil, nil, false)
	for _, c := range []struct{ kind, id, path string }{
		{"note", n.ID, "content/notes/" + n.ID + ".md"},
		{"runbook", rb.ID, "content/runbooks/" + rb.ID + ".md"},
		{"decision", d.ID, "content/decisions/" + d.ID + ".md"},
	} {
		cur, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(c.path)))
		if err != nil {
			t.Fatal(err)
		}
		same := []FileChange{{Path: c.path, Content: cur}}
		if err := RecordPushedDocs(repoDir, same, PushAuthor(projDir, same)); err != nil {
			t.Fatal(err)
		}
		if ev := newestEvent(t, repoDir); ev.Type == c.kind+".edited" {
			t.Errorf("%s: an unchanged push recorded %v", c.kind, ev)
		}
		edited := []FileChange{{Path: c.path, Content: append(cur, []byte("\nmais\n")...)}}
		if err := RecordPushedDocs(repoDir, edited, PushAuthor(projDir, edited)); err != nil {
			t.Fatal(err)
		}
		ev := newestEvent(t, repoDir)
		p := ev.Payload
		if ev.Type != c.kind+".edited" || ev.EntityID != c.id || p["provider"] != "openai" || p["model"] != "gpt-x" || p["source"] != "declared" || p["session"] != "sess-1" {
			t.Errorf("%s: event = %v %v, want %s.edited by openai/gpt-x in sess-1", c.kind, ev.Type, p, c.kind)
		}
	}
}

// F-0621 crit. 3, 4: the writes of a note come from its events, with the
// session; an entity whose events carry no source has none (an empty list).
func TestEntityWrites(t *testing.T) {
	authorEnv(t)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "sess-1")
	t.Setenv("CERNE_PROVIDER", "openai")
	t.Setenv("CERNE_MODEL", "gpt-x")
	repoDir, projDir, _ := newFeatureBackend(t)
	n, err := CreateNote(repoDir, projDir, "Nota lida", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := EntityWrites(repoDir, n.ID)
	if err != nil || len(got) != 1 || got[0].Who() != "openai/gpt-x" || got[0].Session != "sess-1" {
		t.Fatalf("writes = %+v (%v), want one by openai/gpt-x in sess-1", got, err)
	}
	if err := store.AppendEvent(repoDir, domain.NewEvent("N-0099", "note.created", map[string]string{"title": "x"}, "agent:m")); err != nil {
		t.Fatal(err)
	}
	if got, err := EntityWrites(repoDir, "N-0099"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("old entity writes = %#v (%v), want an empty, non-nil list", got, err)
	}
}
