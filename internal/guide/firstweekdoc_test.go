package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// firstWeekTutorial are the guide's tutorial `##` headings, in the order a
// newcomer needs them (E-0004, criterion 8). F-0579: the other four headings
// of that list moved, with their text, to the page of their type; the guide
// keeps them as stubs in a collapsed block at the end, in firstWeekMoved.
var firstWeekTutorial = []string{
	"## After init and after an import",
	"## Ask for the first feature and approve it",
	"## Change your mind and find what went out of force",
}

// firstWeekMoved are those stub headings, in their original order, and the
// page each one links.
var firstWeekMoved = []struct{ heading, page string }{
	{"## Connect your agent", "how-to/connect-agents.md"},
	{"## Search, and when to compile the wiki", "how-to/search-and-compile.md"},
	{"## Create and work the backlog", "how-to/work-the-backlog.md"},
	{"## The daily routine", "how-to/daily-routine.md"},
}

// firstWeekText is the first-week guide with the pages its non-tutorial parts
// moved to (F-0579): the text those guards pin is the same, it just lives in
// the page of its type now, and the guide keeps a stub heading and a link.
func firstWeekText(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	for _, f := range []string{
		"../../docs/first-week.md",
		"../../docs/explanation/the-gauntlet.md",
		"../../docs/explanation/the-approve-check.md",
		"../../docs/how-to/existing-project.md",
		"../../docs/how-to/search-and-compile.md",
		"../../docs/how-to/work-the-backlog.md",
		"../../docs/how-to/daily-routine.md",
	} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(raw)
		all.WriteString("\n")
	}
	return all.String()
}

func TestFirstWeekGuideIsLinkedAndOrdered(t *testing.T) {
	// F-0579: the Quickstart moved from the README to its tutorial page, and
	// "Already have a project?" to a how-to page; both link the first week.
	for _, f := range []string{"../../docs/tutorials/quickstart.md", "../../docs/how-to/existing-project.md"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "(../first-week.md)") {
			t.Errorf("%s does not link docs/first-week.md", f)
		}
	}
	raw, err := os.ReadFile("../../docs/first-week.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	// The tutorial's headings, in order, before the collapsed block of stubs.
	block := strings.Index(doc, "<details>")
	if block < 0 {
		t.Fatal("first-week has no collapsed block of moved sections")
	}
	pos := 0
	for _, h := range firstWeekTutorial {
		i := strings.Index(doc[pos:block], "\n"+h+"\n")
		if i < 0 {
			t.Fatalf("section %q missing or out of order", h)
		}
		pos += i + len(h)
	}
	// Each moved section keeps its heading, in order, and links a page that exists.
	pos = block
	for n, m := range firstWeekMoved {
		i := strings.Index(doc[pos:], "\n"+m.heading+"\n")
		if i < 0 {
			t.Fatalf("moved section %q missing or out of order", m.heading)
		}
		pos += i + len(m.heading)
		next := len(doc)
		if n+1 < len(firstWeekMoved) {
			if j := strings.Index(doc[pos:], "\n"+firstWeekMoved[n+1].heading+"\n"); j >= 0 {
				next = pos + j
			}
		}
		if !strings.Contains(doc[pos:next], "("+m.page+")") {
			t.Errorf("moved section %q does not link %s", m.heading, m.page)
		}
		if _, err := os.Stat("../../docs/" + m.page); err != nil {
			t.Errorf("moved section %q: page %s does not exist", m.heading, m.page)
		}
	}
	if !strings.HasSuffix(guide.FirstWeekURL, "/docs/first-week.md") {
		t.Errorf("FirstWeekURL = %q", guide.FirstWeekURL)
	}
}

func TestGuideAnswersWhatToDoAfterInstalling(t *testing.T) {
	found := guide.Search(guide.Corpus(cli.Root()), "what do I do after installing", 3)
	if len(found) == 0 {
		t.Fatal("no answer")
	}
	first := found[0]
	for _, want := range []string{"cerne init", "cerne next", "first-week.md"} {
		if !strings.Contains(first.Text, want) {
			t.Errorf("first section %q lacks %q", first.Title, want)
		}
	}
}

// B-0072: walking the guide with the 0.15.2 release hit what it left out —
// the .claude/ folder init writes, the plan and result the gates ask for, a
// backlog example that leaves lint red, the test_roots warning — and a check
// it described as reading the spec.
func TestFirstWeekCoversWhatTheReleaseAsks(t *testing.T) {
	doc := firstWeekText(t)
	for _, want := range []string{
		"commit `.claude/settings.json` and `.claude/hooks/`",
		"`cerne feature start` refuses without one",
		"`cerne feature complete` refuses without one",
		"The Gauntlet is an optional quality loop",
		"the check can pass while the goal and the criteria are still empty",
		"`CRITERION-TESTS-CONFIG`",
		"`test_roots`",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("guide lacks %q", want)
		}
	}
	for _, bad := range []string{
		"--parent F-0001",
		"A spec must be written and tagged before it can be approved",
	} {
		if strings.Contains(doc, bad) {
			t.Errorf("guide still has %q", bad)
		}
	}
	found := guide.Search(guide.Corpus(cli.Root()), "do I commit the .claude folder", 3)
	if len(found) == 0 || !strings.Contains(found[0].Text, "`.claude/settings.json` and `.claude/hooks/`") {
		t.Errorf("cerne guide does not answer which .claude files to commit: %+v", found)
	}
}

// T-0013: the guide and the FAQ describe what the code prints, not what the
// first draft of the epic said it would.
func TestFirstWeekTextMatchesWhatTheCodePrints(t *testing.T) {
	doc := firstWeekText(t)
	for _, bad := range []string{
		"same three steps",
		"On a terminal, an import that brings delivered features asks once",
	} {
		if strings.Contains(doc, bad) {
			t.Errorf("guide still claims %q", bad)
		}
	}
	for _, want := range []string{
		"the import asks on a terminal dry-run, never with `--yes`",
		"delivered feature(s) will enter as implemented; add --delivered-state done",
		"First-week guide: " + guide.FirstWeekURL,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("guide lacks %q", want)
		}
	}

	found := guide.Search(guide.Corpus(cli.Root()), "what do I do after installing", 3)
	if len(found) == 0 {
		t.Fatal("no answer")
	}
	for _, bad := range []string{"approve the spec, and accept the delivery", "shows the same three steps"} {
		if strings.Contains(found[0].Text, bad) {
			t.Errorf("FAQ answer claims init prints an accept step: %q", bad)
		}
	}
	faq := guide.Search(guide.Corpus(cli.Root()), "which agents did cerne init connect", 3)
	if len(faq) == 0 || strings.Contains(faq[0].Text, "and every other agent whose folder") {
		t.Errorf("FAQ says init connects every detected agent")
	}
}

// B-0196: with gates.approve = "review" by default, no first-use page tells the
// person to approve as if nobody else could.
func TestFirstUsePagesSayACriticMayApprove(t *testing.T) {
	for _, f := range []string{"README.md", "docs/tutorials/quickstart.md", "docs/first-week.md", "docs/how-to/daily-routine.md"} {
		raw, err := os.ReadFile("../../" + f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "critic agent") && !strings.Contains(string(raw), "a critic that did not write it") {
			t.Errorf("%s does not say a critic may approve the spec", f)
		}
		for _, old := range []string{"waiting for your approval", "Approve the spec on the dashboard.", "Approve the spec: cerne ui"} {
			if strings.Contains(string(raw), old) {
				t.Errorf("%s still says %q", f, old)
			}
		}
	}
	for _, q := range []string{"what do I do after installing", "what are the first steps on a new project"} {
		if found := guide.Search(guide.Corpus(cli.Root()), q, 1); len(found) == 0 || !strings.Contains(found[0].Text, "if a critic agent has not yet") {
			t.Errorf("the first answer to %q does not say a critic may approve the spec", q)
		}
	}
}
