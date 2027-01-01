package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// underEpic puts card id under the open epic E-0001, whose delivered card
// F-0090 answered that the noise notes did not serve it (F-0717).
func underEpic(t *testing.T, repoDir, id string, noise ...string) {
	t.Helper()
	now := time.Now().UTC()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	f.Parent = "E-0001"
	for _, x := range []store.Feature{f,
		{ID: "E-0001", Title: "Epic", State: domain.StateApproved, CreatedAt: now, UpdatedAt: now},
		{ID: "F-0090", Title: "Sibling", Parent: "E-0001", State: domain.StateImplemented, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.SaveFeature(repoDir, x); err != nil {
			t.Fatal(err)
		}
	}
	ev := domain.NewEvent("F-0090", "feature.note_feedback", map[string]string{"helped": "", "noise": strings.Join(noise, ",")}, "agent")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}

// F-0717 crit. 1, 2, 3, 5, 6: the prompt reminder leaves the cut notes out
// before the cap, says nothing of it and logs none of them; a session on no
// card gets today's list; an emptied reminder is silence.
func TestEpicCutOnPromptReminder(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	notes := map[string][2]string{}
	for _, n := range []string{"N-0001", "N-0002", "N-0003", "N-0004"} {
		notes[n] = [2]string{"Webhook cliente timeout " + n, "b"}
	}
	seedEditNotes(t, repoDir, notes)
	underEpic(t, repoDir, id, "N-0001")
	startBoundWork(t, projDir, repoDir, "sess-epic", "Investigar", "--ref", id)
	out, _ := execCerneStdin(t, promptJSON(t, "sess-epic", projDir, promptSymptom), "hook", "prompt-notes")
	if strings.Count(out, "— Webhook") != 3 || strings.Contains(out, "N-0001") || strings.Contains(out, "Left out") {
		t.Fatalf("reminder: %q", out)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	if strings.Contains(string(raw), `"note":"N-0001"`) {
		t.Fatalf("a cut note was logged:\n%s", raw)
	}
	if o, _ := execCerneStdin(t, promptJSON(t, "sess-free", projDir, "webhook cliente timeout N-0001"), "hook", "prompt-notes"); !strings.Contains(o, "N-0001") {
		t.Fatalf("free session: %q", o)
	}
	underEpic(t, repoDir, id, "N-0001", "N-0002", "N-0003", "N-0004")
	startBoundWork(t, projDir, repoDir, "sess-none", "Outra", "--ref", id, "--force")
	if o, err := execCerneStdin(t, promptJSON(t, "sess-none", projDir, promptSymptom), "hook", "prompt-notes"); err != nil || o != "" {
		t.Fatalf("all cut: %v %q", err, o)
	}
}

// F-0717 crit. 1: the epic cuts notes only; a runbook a sibling called noise
// stays in the prompt reminder.
func TestEpicCutNeverCutsARunbook(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	now := time.Now().UTC()
	if err := store.SaveRunbook(repoDir, store.Runbook{ID: "RB-0001", Title: "Webhook cliente timeout runbook", State: domain.RunbookActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Webhook cliente timeout N-0001", "b"}})
	underEpic(t, repoDir, id, "RB-0001", "N-0001")
	startBoundWork(t, projDir, repoDir, "sess-rb", "Investigar", "--ref", id)
	out, _ := execCerneStdin(t, promptJSON(t, "sess-rb", projDir, promptSymptom), "hook", "prompt-notes")
	if !strings.Contains(out, "RB-0001") || strings.Contains(out, "N-0001") {
		t.Fatalf("reminder: %q", out)
	}
}

// sharedComponent saves n active notes on component x, puts card id on it and
// has the delivered card F-0091, outside any epic, answer noise for them there
// (F-0717).
func sharedComponent(t *testing.T, repoDir, id string, n int, noise ...string) {
	t.Helper()
	now := time.Now().UTC()
	for i := 1; i <= n; i++ {
		nid := fmt.Sprintf("N-%04d", i)
		if err := store.SaveNote(repoDir, store.Note{ID: nid, Title: fmt.Sprintf("Rule %d", i), State: domain.NoteActive,
			Components: []string{"x"}, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"x"}
	for _, x := range []store.Feature{f, {ID: "F-0091", Title: "Elsewhere", State: domain.StateDone, CreatedAt: now, UpdatedAt: now}} {
		if err := store.SaveFeature(repoDir, x); err != nil {
			t.Fatal(err)
		}
	}
	contexts := map[string][]string{}
	for _, nid := range noise {
		contexts[nid] = []string{"component:x"}
	}
	raw, _ := json.Marshal(contexts)
	ev := domain.NewEvent("F-0091", "feature.note_feedback", map[string]string{"noise": strings.Join(noise, ","), "contexts": string(raw)}, "agent")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}
