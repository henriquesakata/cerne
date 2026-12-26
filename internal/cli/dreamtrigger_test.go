package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0732 crit. 1, 2, 4, 5: from the answer to the accept: pending shows the
// lists before and after and the answers per context, and no text.
func TestDreamTrigger_IngestPendingAndAccept(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.")
	ev := domain.NewEvent("F-0001", "feature.note_feedback", map[string]string{"helped": "", "noise": "N-0001", "contexts": `{"N-0001":["component:partalpha"]}`}, "human")
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) { return "cerne: answer", store.AppendEvent(repoDir, ev) }); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--notes", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	writeDreamNotesAnswer(t, projDir, "1", `[{"kind":"trigger","target":"N-0001","when":["edit:a.go"],"components":[],"gist":"mind a.go","reason":"only a.go matters"},
		{"kind":"trigger","target":"N-0002","components":[],"reason":"r"}]`)
	out, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Queued 1 proposal(s) from 2 received") || !strings.Contains(out, "never-noise: N-0002") {
		t.Fatalf("ingest: %v\n%s", err, out)
	}
	out, err = execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"#1  trigger  N-0001  Alpha\n", "why: only a.go matters\n",
		"triggers before: edit:Alpha/**\n", "triggers after: edit:a.go (added: edit:a.go; removed: edit:Alpha/**)\n",
		"components before: partalpha\n", "components after: nothing (removed: partalpha)\n",
		"cards: N-0001 helped on 0, noise on 1 (F-0001). By context: component:partalpha: helped 0, noise 1\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Alpha body.", "left out:", "cite it", "would leave"} {
		if strings.Contains(out, not) {
			t.Errorf("pending of a move says %q:\n%s", not, out)
		}
	}
	out, err = execCerne(t, "dream", "accept", "1", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#1 accepted: changed where N-0001 shows up") {
		t.Fatalf("accept: %v\n%s", err, out)
	}
	if n, _ := store.LoadNote(repoDir, "N-0001"); len(n.Components) != 0 || len(n.When) != 1 || n.State != domain.NoteActive {
		t.Errorf("note = %+v", n)
	}
}

// F-0732 crit. 4: a list that stays says so.
func TestPrintDreamNote_TriggerKeepsAList(t *testing.T) {
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 1, Kind: "trigger", Target: "N-0002", From: store.DreamFromNotes,
		ComponentsBefore: []string{"ui"}, NewWhen: &[]string{"bash:make"}}})
	for _, want := range []string{"triggers before: nothing\n", "triggers after: bash:make (added: bash:make)\n", "components: ui (unchanged)\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// F-0748 crit. 3, 4: pending puts the notes proposed for one condition under
// one heading, one line each with the evidence and the past cards, and the
// command that accepts the group; accepting several numbers applies them.
func TestDreamPending_GroupsByCondition(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "human")
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.", "Charlie body.", "Delta body.")
	trigger := func(n int, id, before, after string, p store.DreamProposal) store.DreamProposal {
		p.N, p.Kind, p.Scope, p.Status, p.From = n, "trigger", "project", store.DreamOpen, store.DreamFromNotes
		p.Target, p.Reason, p.WhenBefore, p.NewWhen = id, "because "+id, []string{before}, &[]string{after}
		p.ComponentsBefore = []string{"part" + map[string]string{"N-0001": "alpha", "N-0002": "bravo", "N-0003": "charlie", "N-0004": "delta"}[id]}
		return p
	}
	queue := []store.DreamProposal{
		trigger(1, "N-0001", "edit:Alpha/**", "bash:make", store.DreamProposal{Missed: []string{"F-0001"}, Gist: "new line", Fired: &store.DreamFired{Cards: 3, Matched: 2, NoRecord: 1}}),
		trigger(2, "N-0002", "edit:Bravo/**", "bash:make", store.DreamProposal{Relearned: []string{"F-0002"}, Fired: &store.DreamFired{NoRecord: 4}}),
		trigger(3, "N-0003", "edit:Charlie/**", "always", store.DreamProposal{}),
		trigger(4, "N-0004", "edit:Delta/**", "subject", store.DreamProposal{}),
	}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: queue", store.SaveDreamProposals(repoDir, queue)
	}); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"condition bash:make  (2 notes)  accept: cerne dream accept 1 2\n",
		"  #1  N-0001  Alpha | would have fired in 2 of 3 past cards (1: no record) | Missed on: F-0001 (it was needed and did not arrive) | new gist: new line | was: edit:Alpha/** | why: because N-0001\n",
		"  #2  N-0002  Bravo | past cards: no record | Learned again by: F-0002 | was: edit:Bravo/** | why: because N-0002\n",
		"condition always  (1 note)  accept: cerne dream accept 3\n", "Charlie | every card |",
		"condition subject  (1 note)  accept: cerne dream accept 4\n", "Delta | no card: only a search brings it |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "triggers before") {
		t.Errorf("a grouped proposal is one line:\n%s", out)
	}
	if out, err = execCerne(t, "dream", "accept", "1", "2", "--dir", projDir); err != nil {
		t.Fatalf("accept the group: %v\n%s", err, out)
	}
	for _, id := range []string{"N-0001", "N-0002"} {
		if n, _ := store.LoadNote(repoDir, id); len(n.When) != 1 || n.When[0] != "bash:make" {
			t.Errorf("%s when = %v", id, n.When)
		}
	}
}
