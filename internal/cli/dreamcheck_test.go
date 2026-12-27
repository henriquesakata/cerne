package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0736 crit. 4, 5: from the request to the card by the command line, in an
// isolated project; the card it opens holds no impediment of its document.
func TestDreamCheck_PendingAndAccept(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _ := dreamNotesProject(t, "delegation", "Every command file starts with a package line.")
	if err := os.MkdirAll(filepath.Join(projDir, "cmd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "cmd", "a.go"), []byte("package cmd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", projDir, "add", "cmd/a.go").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := execCerne(t, "dream", "--notes", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	answer := map[string]any{"kind": "check", "target": "N-0001", "title": "Check the package line", "rule": "Every file under cmd/ opens with a package line.",
		"how": "test", "where": "cmd", "message": "Add the package line at the top of the file.", "passes": "    package cmd", "fails": "func main() {}",
		"proof": []any{map[string]any{"note": "N-0001", "text": "Every command file starts with a package line."}}, "reason": "A test can read the files."}
	second := map[string]any{}
	for k, v := range answer {
		second[k] = v
	}
	second["proof"], second["title"] = []any{map[string]any{"note": "N-0001", "text": "file starts with"}}, "Another check"
	data, err := json.Marshal([]any{answer})
	if err != nil {
		t.Fatal(err)
	}
	writeDreamNotesAnswer(t, projDir, "1", string(data))
	if out, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir); err != nil || !strings.Contains(out, "Queued 1 proposal(s)") {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "would leave") || strings.Contains(out, "left out") || strings.Contains(out, "cite it") {
		t.Errorf("a check takes no note out:\n%s", out)
	}
	for _, want := range []string{
		"#1  check  N-0001  Check the package line", "accepting: opens a card for the check; N-0001 does not change",
		"rule: Every file under cmd/ opens with a package line.", "check: a test in cmd", "passes:\n      |     package cmd", "fails:\n      | func main() {}",
		"message: Add the package line at the top of the file.", `proof: N-0001: "Every command file starts with a package line."`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	out, err = execCerne(t, "dream", "accept", "1", "--dir", projDir)
	if err != nil || !strings.Contains(out, "#1 accepted: opened the card F-0001 for the check; N-0001 stays active") {
		t.Fatalf("accept: %v\n%s", err, out)
	}
	out, _ = execCerne(t, "feature", "approve", "F-0001", "--check", "--dir", projDir)
	t.Log(out)
	for _, no := range []string{"incomplete_spec", "spec_missing", "open_clarification", "level_missing", "missing template"} {
		if strings.Contains(out, no) {
			t.Errorf("approve --check lists %s:\n%s", no, out)
		}
	}
}

// F-0736 crit. 6: a proposal that waits for a card is not called stale.
func TestPrintDreamNote_WaitsForTheCard(t *testing.T) {
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 3, Kind: "check", Target: "N-0001", From: store.DreamFromNotes, Scope: "project"},
		StaleNote: "F-0042", StaleWhy: app.DreamStaleCheck})
	if got := b.String(); strings.Contains(got, "stale") || !strings.Contains(got, "waiting: the check of F-0042") {
		t.Errorf("%s", got)
	}
}

// F-0736 crit. 4: pending says a check warns, and shows one case per line.
func TestPrintDreamNote_CheckThatWarns(t *testing.T) {
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 4, Kind: "check", Target: "N-0001", From: store.DreamFromNotes, Scope: "project",
		Check: &store.DreamCheck{Rule: "r", How: "hook", Where: "scripts", Message: "m", Passes: "one\n\ntwo", Fails: "three", Warns: true}}})
	if got := b.String(); !strings.Contains(got, "a hook in scripts that warns and lets the work go on") || !strings.Contains(got, "passes:\n      | one\n      | two\n") {
		t.Errorf("%s", got)
	}
}

// F-0736: a comment line heads the cases below it in pending, one line, no
// case of its own.
func TestPrintDreamNote_CheckCommentHeadsTheCases(t *testing.T) {
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 4, Kind: "check", Target: "N-0001", From: store.DreamFromNotes, Scope: "project",
		Check: &store.DreamCheck{Rule: "r", How: "lint", Where: "scripts", Message: "m", Passes: "// a.go\none\ntwo", Fails: "// a.go\nthree"}}})
	if got := b.String(); !strings.Contains(got, "passes:\n      // a.go\n      | one\n      | two\n") || !strings.Contains(got, "fails:\n      // a.go\n      | three\n") {
		t.Errorf("%s", got)
	}
}

// F-0736 crit. 5: with the flow off a check waits; it is not called stale.
func TestPrintDreamNote_WaitsForTheFlow(t *testing.T) {
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 3, Kind: "check", Target: "N-0001", From: store.DreamFromNotes, Scope: "project"},
		StaleNote: "N-0001", StaleWhy: app.DreamStaleNoFlow})
	if got := b.String(); strings.Contains(got, "stale") || !strings.Contains(got, "waiting: the feature flow is off") || strings.Contains(got, "card is done") {
		t.Errorf("%s", got)
	}
}

// B-0169: pending says a check waits for a module and how to answer.
func TestPrintDreamNote_CheckAsksTheModule(t *testing.T) {
	v := app.DreamView{DreamProposal: store.DreamProposal{N: 4, Kind: "check", Target: "N-0001", From: store.DreamFromNotes, Scope: "project",
		Check: &store.DreamCheck{Rule: "r", How: "test", Where: "cmd", Message: "m", Passes: "p", Fails: "f"}}}
	var b strings.Builder
	printDreamNote(&b, v)
	if strings.Contains(b.String(), "--module") {
		t.Errorf("nothing to answer:\n%s", b.String())
	}
	v.Modules = []string{"one", "commons"}
	printDreamNote(&b, v)
	if want := "module: say which one the card is of (one, commons): cerne dream accept 4 --module <module>"; !strings.Contains(b.String(), want) {
		t.Errorf("lacks %q:\n%s", want, b.String())
	}
}

// B-0169: a module answers for one proposal.
func TestDreamAccept_ModuleIsForOne(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _ := dreamNotesProject(t, "delegation", "A note.")
	if _, err := execCerne(t, "dream", "accept", "1", "2", "--module", "one", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "one proposal at a time") {
		t.Errorf("%v", err)
	}
}

// B-0170: pending says a check waits for a capability, and each line carries
// every answer the accept takes.
func TestPrintDreamNote_CheckAsksTheCapability(t *testing.T) {
	v := app.DreamView{Modules: []string{"one", "commons"}, Capabilities: []app.DreamCapability{{ID: "C-0001", Path: "A"}},
		DreamProposal: store.DreamProposal{N: 4, Kind: "check", Target: "N-0001", From: store.DreamFromNotes, Scope: "project",
			Check: &store.DreamCheck{Rule: "r", How: "test", Where: "cmd", Message: "m", Passes: "p", Fails: "f"}}}
	var b strings.Builder
	printDreamNote(&b, v)
	for _, want := range []string{
		"module: say which one the card is of (one, commons): cerne dream accept 4 --module <module> --capability C-…",
		"capability: say which one the card is of (cerne capability list --tree): cerne dream accept 4 --module <module> --capability C-…",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// B-0170: a capability answers for one proposal.
func TestDreamAccept_CapabilityIsForOne(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _ := dreamNotesProject(t, "delegation", "A note.")
	if _, err := execCerne(t, "dream", "accept", "1", "2", "--capability", "C-0001", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "one proposal at a time") {
		t.Errorf("%v", err)
	}
}
