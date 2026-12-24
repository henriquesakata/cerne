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
	if err := os.WriteFile(filepath.Join(projDir, "CLAUDE.md"), []byte("# Rules\n\nDeploy when the pipeline is green.\n"), 0o644); err != nil {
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
{"kind":"conflict","question":"Is Tuesday the only deploy day?","reason":"They give different days.","sides":[
 {"id":"N-0001","quote":"Deploy only on Tuesdays.","other":"Deploy on Tuesdays.","gist":"Tuesdays.","removed":["any day"]},
 {"id":"N-0002","quote":"Deploy on any day of the week.","other":"Deploy on any day.","gist":"Any day.","removed":[]}]},
{"kind":"conflict","question":"Does a green pipeline allow a deploy?","reason":"One waits for Tuesday.","sides":[
 {"id":"N-0001","quote":"Deploy only on Tuesdays.","other":"Deploy when green, on a Tuesday."},
 {"id":"CLAUDE.md","quote":"Deploy when the pipeline is green.","other":"Deploy when green.","gist":"Green.","removed":[]}]}]`)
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
		"#2  conflict  N-0001 / CLAUDE.md", "if N-0001 holds, edit CLAUDE.md line 3 yourself (cerne does not change it):",
		"cerne dream accept 2 --keep <N-0001 or CLAUDE.md>", "cerne dream reject 2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	if _, err := execCerne(t, "dream", "accept", "1", "--dir", projDir); !errors.Is(err, app.ErrDreamKeep) {
		t.Errorf("accept without --keep: %v", err)
	}
	if _, err := execCerne(t, "dream", "accept", "1", "2", "--keep", "N-0001", "--dir", projDir); !errors.Is(err, app.ErrDreamKeep) {
		t.Errorf("--keep with two proposals: %v", err)
	}
	// in a batch it is skipped, and the command says so
	if out, err := execCerne(t, "dream", "accept", "1", "2", "--dir", projDir); err == nil || !strings.Contains(out, "#1 not accepted") || !strings.Contains(out, "--keep N-0002") {
		t.Errorf("batch: %v\n%s", err, out)
	}
	out, err = execCerne(t, "dream", "accept", "2", "--keep", "N-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#2 accepted: N-0001 holds") || !strings.Contains(out, "CLAUDE.md was not changed: edit line 3") {
		t.Errorf("accept against a file: %v\n%s", err, out)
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
