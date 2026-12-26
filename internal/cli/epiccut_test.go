package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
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

// wantCutIndex asserts the binding output lists shown, in order, then the line
// that names what the epic left out, and that nothing left out was delivered.
func wantCutIndex(t *testing.T, repoDir, out, id string, shown []string, left string) {
	t.Helper()
	var got []string
	for _, l := range outLines(out) {
		if strings.HasPrefix(l, "  [") {
			got = append(got, strings.Fields(l)[1])
		}
	}
	if strings.Join(got, " ") != strings.Join(shown, " ") {
		t.Fatalf("listed %v, want %v:\n%s", got, shown, out)
	}
	line := "Left out (they did not serve the delivered cards of epic E-0001): " + left + ". All of them: cerne context " + id + " --all\n"
	if !strings.Contains(out, line) {
		t.Fatalf("no %q:\n%s", line, out)
	}
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "notedelivery.ndjson"))
	for _, n := range strings.Split(left, ", ") {
		if strings.Contains(string(raw), `"note":"`+n+`"`) {
			t.Fatalf("%s was left out and logged:\n%s", n, raw)
		}
	}
}

// F-0717 crit. 1, 2, 5: feature start leaves the cut notes out before the cap,
// so the next ones take their place, then names them; the last line stays.
func TestEpicCutOnFeatureStart(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, "E-0001", 6)
	underEpic(t, repoDir, id, "N-0001", "N-0002")
	out := stdoutOf(t, "feature", "start", id, "--dir", projDir)
	wantCutIndex(t, repoDir, out, id, []string{"N-0003", "N-0004", "N-0005"}, "N-0001, N-0002")
	more := strings.Index(out, "  and 1 more: cerne context "+id+"\n")
	if more < 0 || more > strings.Index(out, "Left out") {
		t.Fatalf("count of the rest, then the cut:\n%s", out)
	}
	if last := outLines(out)[len(outLines(out))-1]; last != "Task package: cerne context "+id {
		t.Fatalf("last line %q", last)
	}
}

// F-0717 crit. 5: the line names ten ids and counts the rest; a cut that
// empties the list leaves only the line.
func TestEpicCutNamesTenAndAnEmptiedList(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := approvedWithPlan(t, projDir, repoDir)
	seedInformingNotes(t, repoDir, "E-0001", 12)
	underEpic(t, repoDir, id, "N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006",
		"N-0007", "N-0008", "N-0009", "N-0010", "N-0011", "N-0012")
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", true)
	out := b.String()
	want := "Left out (they did not serve the delivered cards of epic E-0001): N-0001, N-0002, N-0003, N-0004, N-0005, N-0006, N-0007, N-0008, N-0009, N-0010 and 2 more. All of them: cerne context " + id + " --all\n"
	if !strings.HasPrefix(out, want) || strings.Contains(out, "No note informs") || strings.Contains(out, "Notes that inform") {
		t.Fatalf("out:\n%s", out)
	}
	if deliveryLines(t, repoDir) != 0 {
		t.Fatal("a cut note was logged")
	}
}

// F-0717 crit. 1, 2, 5: work start --ref and a subagent's start cut too.
func TestEpicCutOnWorkStartAndSubagentStart(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	seedInformingNotes(t, repoDir, "E-0001", 4)
	underEpic(t, repoDir, id, "N-0001")
	out := stdoutOf(t, "work", "start", "Investigar erro X", "--ref", id, "--dir", projDir)
	wantCutIndex(t, repoDir, out, id, []string{"N-0002", "N-0003", "N-0004"}, "N-0001")
	bindsTo(t, projDir, repoDir, "sess-tail", `cerne work start "Investigar erro X" --ref F-0001 | tail -1`, outLines(out)[len(outLines(out))-1], "W-0001")
	if err := app.BindSession(filepath.Dir(repoDir), "sess-sub", "W-0001"); err != nil {
		t.Fatal(err)
	}
	wantCutIndex(t, repoDir, sessionTask("demo", projDir, "sess-sub", ""), id, []string{"N-0002", "N-0003", "N-0004"}, "N-0001")
}

// F-0717 crit. 1, 2, 5: handoff take cuts too.
func TestEpicCutOnHandoffTake(t *testing.T) {
	projDir, repoDir := handoffProject(t)
	seedInformingNotes(t, repoDir, "E-0001", 4)
	underEpic(t, repoDir, "F-0001", "N-0002")
	out := stdoutOf(t, "handoff", "take", "HO-0001", "--note", "li", "--dir", projDir)
	wantCutIndex(t, repoDir, out, "F-0001", []string{"N-0001", "N-0003", "N-0004"}, "N-0002")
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

// F-0717 crit. 6: the cut touches neither cerne context nor cerne search, the
// on-edit warning, a card of another epic, a card with no epic or the notes'
// state.
func TestEpicCutChangesNothingElse(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	alone := newFeature(t, projDir, "Feature B", 2)
	far := newFeature(t, projDir, "Feature C", 3)
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Webhook cliente timeout", "see infra/release.sh"}})
	n, err := store.LoadAllNotes(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	n[0].Informs = []string{"E-0001", "E-0002", alone}
	if err := store.SaveNote(repoDir, n[0]); err != nil {
		t.Fatal(err)
	}
	underEpic(t, repoDir, id)
	other, err := store.LoadFeature(repoDir, far)
	if err != nil {
		t.Fatal(err)
	}
	other.Parent = "E-0002"
	now := time.Now().UTC()
	for _, x := range []store.Feature{other, {ID: "E-0002", Title: "Other epic", State: domain.StateApproved, CreatedAt: now, UpdatedAt: now}} {
		if err := store.SaveFeature(repoDir, x); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	read := func() []string {
		return []string{
			mustCerne(t, "context", id, "--dir", projDir),
			mustCerne(t, "context", id, "--json", "--dir", projDir),
			mustCerne(t, "search", "Webhook", "--dir", projDir),
		}
	}
	before := read()
	underEpic(t, repoDir, id, "N-0001")
	after := read()
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("read %d changed:\n%s\n---\n%s", i, before[i], after[i])
		}
	}
	index := func(card string) string {
		var b strings.Builder
		printTaskIndex(&b, projDir, repoDir, card, "", false)
		return b.String()
	}
	if o := index(id); !strings.Contains(o, "Left out") {
		t.Fatalf("the cut is not active:\n%s", o)
	}
	for _, card := range []string{alone, far} {
		if o := index(card); !strings.Contains(o, "N-0001  Webhook") || strings.Contains(o, "Left out") {
			t.Errorf("%s:\n%s", card, o)
		}
	}
	startBoundWork(t, projDir, repoDir, "sess-edit", "Mexer", "--ref", id)
	if o, _ := execCerneStdin(t, editJSON(t, "sess-edit", projDir, "infra/release.sh"), "hook", "work-gate"); !strings.Contains(o, "N-0001") {
		t.Errorf("the edit warning is gone: %q", o)
	}
	if n, err := store.LoadAllNotes(repoDir); err != nil || n[0].State != domain.NoteActive {
		t.Errorf("note: %+v %v", n, err)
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

// F-0717 crit. 1, 2, 5: a card with no epic leaves out what the context
// rejects and says so; the prompt reminder does not use that group.
func TestContextCutOnBindingPointNotOnPrompt(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	sharedComponent(t, repoDir, id, 4, "N-0001")
	out := stdoutOf(t, "work", "start", "Investigar", "--ref", id, "--dir", projDir)
	line := "Left out (they did not serve the delivered cards that got them in the same context): N-0001. All of them: cerne context " + id + " --all\n"
	if !strings.Contains(out, line) || strings.Contains(out, "[c] N-0001") || strings.Count(out, "  [c] ") != 3 {
		t.Fatalf("out:\n%s", out)
	}
	seedEditNotes(t, repoDir, map[string][2]string{"N-0001": {"Webhook cliente timeout", "b"}})
	startBoundWork(t, projDir, repoDir, "sess-ctx", "Outra", "--ref", id, "--force")
	if o, _ := execCerneStdin(t, promptJSON(t, "sess-ctx", projDir, promptSymptom), "hook", "prompt-notes"); !strings.Contains(o, "N-0001") {
		t.Fatalf("reminder: %q", o)
	}
}

// F-0717 crit. 5: notes rejected by the two groups name both in one line.
func TestCutLineNamesBothReasons(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature A", 1)
	sharedComponent(t, repoDir, id, 5, "N-0001")
	underEpic(t, repoDir, id, "N-0002")
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, id, "", false)
	line := "Left out (they did not serve the delivered cards of epic E-0001 or those that got them in the same context): N-0001, N-0002. All of them: cerne context " + id + " --all\n"
	if !strings.Contains(b.String(), line) {
		t.Fatalf("out:\n%s", b.String())
	}
}
