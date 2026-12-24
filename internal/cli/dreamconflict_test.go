package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0735 crit. 1, 5, 7: from the request to the accept by the command line.
func TestDreamConflict_PendingAndKeep(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, repoDir := dreamNotesProject(t, "delegation", "Deploy only on Tuesdays.", "Deploy on any day of the week.")
	if err := os.WriteFile(filepath.Join(projDir, "CLAUDE.md"), []byte("# Rules\n\nDeploy when the\npipeline is green.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", projDir, "add", "CLAUDE.md").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := execCerne(t, "dream", "--notes", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	request, err := os.ReadFile(filepath.Join(projDir, ".docs", "dream", ".pending", "notes-1.md"))
	if err != nil || !strings.Contains(string(request), "=== CLAUDE.md ===\n# Rules") {
		t.Fatalf("the request lacks the instruction file: %v", err)
	}
	writeDreamNotesAnswer(t, projDir, "1", `[
{"kind":"conflict","question":"Is Tuesday the only deploy day?","reason":"They give different days.","settle":"Read the deploy job.","sides":[
 {"id":"N-0001","quote":"Deploy only on Tuesdays.","other":"Deploy on Tuesdays.","stake":"Bravo loses its freedom.","gist":"Tuesdays.","removed":["any day"]},
 {"id":"N-0002","quote":"Deploy on any day of the week.","other":"Deploy on any day.","stake":"The Tuesday job is turned off.","gist":"Any day.","removed":[]}]},
{"kind":"conflict","question":"Does a green pipeline allow a deploy?","reason":"One waits for Tuesday.","settle":"Ask the on-call person.","sides":[
 {"id":"N-0001","quote":"Deploy only on Tuesdays.","other":"Deploy when green, on a Tuesday.","stake":"Green waits for Tuesday."},
 {"id":"CLAUDE.md","quote":"Deploy when the\npipeline is green.","other":"Deploy when green.","stake":"The gate changes.","gist":"Green.","removed":[]}]}]`)
	if out, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir); err != nil || !strings.Contains(out, "Queued 2") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "would leave") {
		t.Errorf("a contradiction takes no note out until a person chooses:\n%s", out)
	}
	for _, want := range []string{
		"#1  conflict  N-0001 / N-0002  Is Tuesday the only deploy day?", `N-0001 (Alpha) says: "Deploy only on Tuesdays."`, `N-0002 (Bravo) says: "Deploy on any day of the week."`,
		"if N-0001 holds, N-0002 is replaced by:", "      | Deploy on Tuesdays.", "left out: any day", "if CLAUDE.md holds, N-0001 is replaced by:",
		"#2  conflict  N-0001 / CLAUDE.md", "if N-0001 holds, edit CLAUDE.md yourself (cerne does not change it): from line 3 on, put this in the place of the words quoted above:",
		`CLAUDE.md says: "Deploy when the pipeline is green."`,
		"choose: cerne dream accept 2 --keep N-0001", "choose: cerne dream accept 2 --keep CLAUDE.md",
		`both hold (the proposal leaves, both texts stay): cerne dream reject 2 --reason "both hold"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	// each quote with its stake and its answer, then how to find out, the reason
	// and only then the long texts
	rest := out
	for _, next := range []string{
		`N-0001 (Alpha) says:`, "if it holds: Bravo loses its freedom.", "choose: cerne dream accept 1 --keep N-0001",
		`N-0002 (Bravo) says:`, "if it holds: The Tuesday job is turned off.", "choose: cerne dream accept 1 --keep N-0002",
		"both hold (", "to find out: Read the deploy job.", "why: They give different days.", "if N-0001 holds, N-0002 is replaced by:",
	} {
		_, after, found := strings.Cut(rest, next)
		if !found {
			t.Fatalf("pending lacks %q in its place:\n%s", next, out)
		}
		rest = after
	}
	if _, err := execCerne(t, "dream", "accept", "1", "--dir", projDir); !errors.Is(err, app.ErrDreamKeep) {
		t.Errorf("accept without --keep: %v", err)
	}
	if _, err := execCerne(t, "dream", "accept", "1", "2", "--keep", "N-0001", "--dir", projDir); !errors.Is(err, app.ErrDreamKeep) {
		t.Errorf("--keep with two proposals: %v", err)
	}
	if _, err := execCerne(t, "dream", "accept", "2", "--dir", projDir); err == nil || !strings.Contains(err.Error(), `CLAUDE.md says: "Deploy when the pipeline is green."`) {
		t.Errorf("the refusal keeps the line break: %v", err)
	}
	// in a batch it is skipped, and the command says so
	if out, err := execCerne(t, "dream", "accept", "1", "2", "--dir", projDir); err == nil || !strings.Contains(out, "#1 not accepted") || !strings.Contains(out, "--keep N-0002") {
		t.Errorf("batch: %v\n%s", err, out)
	}
	out, err = execCerne(t, "dream", "accept", "2", "--keep", "N-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#2 accepted: N-0001 holds") || !strings.Contains(out, "CLAUDE.md was not changed: from line 3 on, replace") {
		t.Errorf("accept against a file: %v\n%s", err, out)
	}
	if !strings.Contains(out, `replace "Deploy when the pipeline is green."`) {
		t.Errorf("the quote keeps its line break:\n%s", out)
	}
	out, err = execCerne(t, "dream", "accept", "1", "--keep", "N-0002", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#1 accepted: N-0002 holds; N-0001 replaced by N-0003") {
		t.Errorf("accept between notes: %v\n%s", err, out)
	}
	if q, _ := store.LoadDreamProposals(repoDir); q[0].Status != store.DreamAccepted || q[1].Status != store.DreamAccepted {
		t.Errorf("queue = %+v", q)
	}
}

// F-0735 crit. 5: a contradiction whose sides an older cerne dropped is not
// printed as a change of text.
func TestPrintDreamNote_ConflictWithoutSides(t *testing.T) {
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 3, Kind: "conflict", Target: "N-0001", From: store.DreamFromNotes, Scope: "project"}})
	if got := b.String(); strings.Contains(got, "after:") || !strings.Contains(got, "an older cerne") || !strings.Contains(got, "cerne dream reject 3") {
		t.Errorf("%s", got)
	}
}

// F-0735 crit. 5: a proposal queued before stakes and settle existed still shows.
func TestPrintDreamNote_ConflictWithoutStake(t *testing.T) {
	var b strings.Builder
	v := app.DreamView{DreamProposal: store.DreamProposal{N: 3, Kind: "conflict", Target: "N-0001", From: store.DreamFromNotes, Scope: "project",
		Sides: []store.DreamSide{{ID: "N-0001", Quote: "One.", Other: "x"}, {ID: "CLAUDE.md", Quote: "Two\nlines.", Other: "y"}}}}
	v.SidesSeen = make([]app.DreamSideSeen, 2)
	printDreamNote(&b, v)
	got := b.String()
	if strings.Contains(got, "if it holds:") || strings.Contains(got, "to find out:") || !strings.Contains(got, `says: "Two lines."`) || !strings.Contains(got, "cerne dream accept 3 --keep N-0001") {
		t.Errorf("%s", got)
	}
}

// F-0735 crit. 6: a decision that would lose comes with the command that
// replaces it, before the person answers.
func TestPrintDreamNote_ConflictWithADecisionShowsTheCommand(t *testing.T) {
	var b strings.Builder
	v := app.DreamView{DreamProposal: store.DreamProposal{N: 3, Kind: "conflict", Target: "N-0001", From: store.DreamFromNotes, Scope: "project",
		Sides: []store.DreamSide{{ID: "N-0001", Quote: "One.", Other: "x"}, {ID: "D-0002", Quote: "Two.", Other: "y"}}}}
	v.SidesSeen = make([]app.DreamSideSeen, 2)
	printDreamNote(&b, v)
	if want := `then: cerne decision supersede D-0002 --by D-NNNN --reason "N-0001 holds"`; !strings.Contains(b.String(), want) {
		t.Errorf("lacks %q:\n%s", want, b.String())
	}
}
