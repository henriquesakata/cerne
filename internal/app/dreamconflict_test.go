package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0735 crit. 1: the pass over the sessions still writes its instruction
// files as before, now that both passes share the code.
func TestBuildDreamPrompt_InstructionSectionUnchanged(t *testing.T) {
	instr := []lint.InstructionFile{{Path: "CLAUDE.md", Text: "Run `make test`.\n"}, {Path: "link/AGENTS.md", Text: "x", Symlink: true}, {Path: "GEMINI.md", Text: strings.Repeat("a", dreamInstructionBudget)}, {Path: "z/CLAUDE.md", Text: "late"}}
	got := BuildDreamPrompt(doclang.EN, DreamPass{}, instr, nil, "", "out.json")
	want := "Instruction files of the project (read them to find an instruction the sessions contradict):\n=== CLAUDE.md ===\nRun `make test`.\n=== GEMINI.md ===\n" +
		strings.Repeat("a", dreamInstructionBudget-len("Run `make test`.\n")) + "\n[cut]\n\nActive notes"
	if !strings.Contains(got, want) {
		t.Errorf("the section changed:\n%.600s", got[strings.Index(got, "Instruction files"):])
	}
}

// conflictDecision writes an active decision with its document.
func conflictDecision(t *testing.T, repo, proj, id, state, doc string, at time.Time) {
	t.Helper()
	err := MutateAndSnapshot(repo, proj, func() (string, error) {
		if err := store.SaveDecision(repo, store.Decision{ID: id, Title: "Title of " + id, State: domain.DecisionState(state), CreatedAt: at}); err != nil {
			return "", err
		}
		p := filepath.Join(repo, "content", "decisions", id+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		return "cerne: seed decision", os.WriteFile(p, []byte(doc), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// F-0735 crit. 1
func TestBuildDreamNotes_InstructionsAndDecisions(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "Alpha body."})
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	conflictDecision(t, repo, proj, "D-0001", "active", "## Contexto\n\nOld context.\n\n## Decisão\n\nWe deploy any day.\n\n### Detail\n\nAlso on holidays.\n\n## Consequências\n\nNone of this.\n", at)
	conflictDecision(t, repo, proj, "D-0002", "active", "## Context\n\nc\n\n## Decision\n\nWe use tabs.\npassword = hunter2hunter2\n", at.AddDate(0, 0, 1))
	conflictDecision(t, repo, proj, "D-0003", "retired", "## Decision\n\nRetired words.\n", at.AddDate(0, 0, 2))
	conflictDecision(t, repo, proj, "D-0004", "active", "## Decision\n\n"+strings.Repeat("b", dreamInstructionBudget)+"\n", at.AddDate(0, 0, -1))
	instr := []lint.InstructionFile{{Path: "CLAUDE.md", Text: "Run `make test`.\n"}}

	pass, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, at, instr...)
	if err != nil {
		t.Fatal(err)
	}
	got := parts[0]
	for _, want := range []string{"=== CLAUDE.md ===\nRun `make test`.", "=== Decision D-0001: Title of D-0001 ===", "We deploy any day.", "Also on holidays.", "We use tabs.", "[redacted]", "D-0004"} {
		if !strings.Contains(got, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	for _, not := range []string{"Old context.", "None of this.", "hunter2", "Retired words.", "D-0003", "bbbb"} {
		if strings.Contains(got, not) {
			t.Errorf("the request holds %q", not)
		}
	}
	claude, d2, d1 := strings.Index(got, "=== CLAUDE.md"), strings.Index(got, "=== Decision D-0002"), strings.Index(got, "=== Decision D-0001")
	if !(claude < d2 && d2 < d1) {
		t.Errorf("order: CLAUDE.md %d, D-0002 %d, D-0001 %d; want the files, then the newest decision first", claude, d2, d1)
	}
	if !strings.Contains(got, "Left out for size, not shown: D-0004") {
		t.Error("what was cut is not named")
	}
	if len(pass.Instructions) != 1 || pass.Instructions[0] != "CLAUDE.md" {
		t.Errorf("pass.Instructions = %v", pass.Instructions)
	}

	big := []lint.InstructionFile{{Path: "CLAUDE.md", Text: strings.Repeat("c", dreamInstructionBudget+1)}, {Path: "AGENTS.md", Text: "never shown"}}
	_, parts, err = BuildDreamNotes(repo, proj, cache, "", notesFile, at, big...)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parts[0], "[cut]") || !strings.Contains(parts[0], "Left out for size, not shown: AGENTS.md, D-0002") || strings.Contains(parts[0], "never shown") {
		t.Errorf("a file over the budget: the cut is not said")
	}
}

// F-0735 crit. 2, 3
func TestBuildDreamNotes_TheRequestOffersTheConflictKind(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "Alpha body."})
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(parts[0], `\n`) || strings.Contains(parts[0], "deduced:") {
		t.Error("the request holds an escaped line break, or an English mark for a text in another language")
	}
	for _, want := range []string{
		`{"kind": "conflict", "question": "", "sides": [{"id": "N-0001", "quote": ""`, `"other"`,
		"exception", "different versions", "platforms", "scopes", "erratum of a note that corrects its own body", `"supersede"`,
		"In doubt, stay silent", "Do not say which side you think is right",
		`"own": {"text": ""}}], "reason": "", "settle": "", "condition": ""}`, `"stake": ""`, "Measure both sides the same way", "only a person's decision settles it",
		`In "reason", "stake" and "settle", mark as a deduction what no text says`, "give the id of any third text",
		"prefer neither.\n  - In ", "in the language you are answering in",
		"in the place of your quote from it, and nothing else", "which way it goes", "When the answer can differ by case",
		"a sentence that only made sense under the rule that lost",
		"quote that sentence too", `with " […] " between them, in the order they come in the text`, "from an instruction file, one passage; 600 characters at most",
	} {
		if !strings.Contains(parts[0], want) {
			t.Errorf("the request lacks %q", want)
		}
	}
}

// F-0735 crit. 1: a "# " inside a code block does not end the Decision section,
// and an active decision without one is named as not shown.
func TestDreamNotesSources_FencedHeadingsAndNoDecisionSection(t *testing.T) {
	repo, proj, _ := notesProject(t, nil)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	conflictDecision(t, repo, proj, "D-0001", "active", "## Decision\n\nRun this.\n\n```sh\n# a shell comment\n## not a heading\nmake deploy\n```\n\nAfter the block.\n\n## Consequences\n\nNot shown.\n", at)
	conflictDecision(t, repo, proj, "D-0002", "active", "# Title\n\nWritten freely, no such section.\n", at)
	conflictDecision(t, repo, proj, "D-0003", "retired", "Gone.\n", at)
	got, _, err := dreamNotesSources(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# a shell comment", "make deploy", "After the block.", "No Decision section, not shown: D-0002\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("the sources lack %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"Not shown.", "Written freely", "D-0003"} {
		if strings.Contains(got, not) {
			t.Errorf("the sources hold %q", not)
		}
	}
}

// F-0740 crit. 1
func TestBuildDreamNotes_TheRequestAsksWhenEachSideHolds(t *testing.T) {
	repo, proj, cache := notesProject(t, nil)
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "Alpha body."})
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"condition": ""`, `"own": {"text": "", "gist": "", "removed": [""]}`, `"own": {"text": ""}`,
		`"condition" is one sentence`, "the case in which it holds", "written in a text of this request or in a file you opened", "with its id or path",
		"texts that themselves say they are about different versions", "both speak as if they always held, while the case that separates them is written elsewhere, are a contradiction with a condition",
		"where it comes from", `leave "condition" and "own" out`, "never a way out of the question",
		`then "settle" does not repeat what each text would say`,
		"which side holds in which case", `"in case P the first holds, in case Q the second"`, "choose without reading the texts",
		"the whole decision that would replace it", `first line "# <its new title>"`, "the section names the current decision uses",
		"open it whole with 'cerne show D-NNNN'", "keep the context and the consequences that still hold and adapt the ones that change",
		"When you cannot open it, say so in one sentence", "instead of guessing", "Write only what it and the texts say, inventing nothing", "leave out a section you have no source for",
		`"## ` + doclang.Section(doclang.Decision, "Context", store.DocsLanguage(repo)) + `"`, `"## ` + doclang.Section(doclang.Decision, "Consequences", store.DocsLanguage(repo)) + `"`,
		"Each own text is read alone later: it states every case, what holds in each, and the id or path the case comes from",
		"Every sentence that holds in only one case says which one", "no sentence of the old rule stays without its case",
		"A note's own text never cites by id a decision that is a side", "a new one takes its place, and the id would point at the old rule",
		"name what it is about", "Notes and files are still cited by id or path",
		"adapted to both cases",
		"Say what holds from now on", "cite the other side only as the place of its case", "do not tell what a side used to say",
		"the reason is why there are two cases, not which text said what", "a prohibition, an error message, a check, the reason", "Both texts change: a side that already states its case does not make a contradiction",
	} {
		if !strings.Contains(parts[0], want) {
			t.Errorf("the request lacks %q", want)
		}
	}
}
