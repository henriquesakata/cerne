package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// firstWeekSections are the guide's `##` headings, in the order a newcomer
// needs them (E-0004, criterion 8).
var firstWeekSections = []string{
	"## After init and after an import",
	"## Connect your agent",
	"## Ask for the first feature and approve it",
	"## Change your mind and find what went out of force",
	"## Search, and when to compile the wiki",
	"## Create and work the backlog",
	"## The daily routine",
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
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	// F-0579: "Already have a project?" moved to a how-to page; the README keeps
	// a stub heading, so the link is checked in the page and in the Quickstart.
	rest := string(readme)[strings.Index(string(readme), "## Quickstart"):]
	if j := strings.Index(rest, "\n### Already have a project?"); j >= 0 {
		rest = rest[:j]
	}
	if !strings.Contains(rest, "(docs/first-week.md)") {
		t.Error("README section \"## Quickstart\" does not link docs/first-week.md")
	}
	howto, err := os.ReadFile("../../docs/how-to/existing-project.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(howto), "(../first-week.md)") {
		t.Error("docs/how-to/existing-project.md does not link docs/first-week.md")
	}
	doc, err := os.ReadFile("../../docs/first-week.md")
	if err != nil {
		t.Fatal(err)
	}
	pos := 0
	for _, h := range firstWeekSections {
		i := strings.Index(string(doc)[pos:], "\n"+h+"\n")
		if i < 0 {
			t.Fatalf("section %q missing or out of order", h)
		}
		pos += i + len(h)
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
