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
	writeDreamNotesAnswer(t, projDir, "1", `[{"kind":"trigger","target":"N-0001","when":["edit:a.go"],"components":[],"reason":"only a.go matters"},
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
