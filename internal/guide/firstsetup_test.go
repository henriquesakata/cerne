package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// firstWhole asks the guide and returns the first answer, which must be the
// entry whose title starts with title, whole (without the guide's cut).
func firstWhole(t *testing.T, corpus []guide.Section, q, title string) string {
	t.Helper()
	got := guide.Search(corpus, q, 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, title) {
		t.Errorf("%q: first result is not %q: %+v", q, title, got)
		return ""
	}
	if strings.HasSuffix(got[0].Text, "…") {
		t.Errorf("%q: the guide cuts the section:\n%s", q, got[0].Text)
	}
	return got[0].Text
}

func inOrder(t *testing.T, q, text string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(text[at:], p)
		if i < 0 {
			t.Errorf("%q: %q missing or out of order:\n%s", q, p, text)
			return
		}
		at += i + len(p)
	}
}

// F-0722 crit. 1
func TestGuideAnswersTheFirstSetup(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"first setup", "how do I set up cerne in a new project", "set up cerne in this project"} {
		text := firstWhole(t, corpus, q, "First setup:")
		inOrder(t, q, text, "1. `cerne init`", "2. Connect", "3. Interview the human", "4. Slim the instruction file",
			"5. Look at what", "6. Register the first feature", "a knowledge-only project has no cards", "7. Commit the files", "The human's part")
	}
}

// F-0722 crit. 2
func TestGuideAnswersWhatStaysInTheInstructionFile(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"what stays in CLAUDE.md",
		"what stays in AGENTS.md",
		"what should CLAUDE.md or AGENTS.md contain in a cerne project",
		"my AGENTS.md is too long, what do I move to cerne",
		"which rules belong in CLAUDE.md and which in cerne notes",
		"o que fica no CLAUDE.md e no AGENTS.md",
	} {
		text := firstWhole(t, corpus, q, "What stays in CLAUDE.md or AGENTS.md")
		for _, want := range []string{
			"how to build, test and run", "the conventions of every task", "what only the human does", "on using cerne",
			"a rule for one part of the code: a note shown when that part is edited, `cerne note new \"<title>\" --file <body.md> --when \"edit:<dir>/**\"`",
			"a choice and its why: `cerne decision new`", "a procedure: `cerne runbook new`", "a source: `cerne reference new`",
			"what the code, a test or CI already says: nowhere, just remove it",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%q: lacks %q:\n%s", q, want, text)
			}
		}
	}
}

// F-0722 crit. 3: the two locks come before the lists.
func TestGuidePutsTheTwoLocksFirst(t *testing.T) {
	q := "what stays in CLAUDE.md"
	text := firstWhole(t, guide.Corpus(cli.Root()), q, "What stays in CLAUDE.md or AGENTS.md")
	const yes, show = "Change nothing before the human's yes", "only after `cerne show <id>` opens the entity"
	inOrder(t, q, text, yes, show, "**Stays:**", "**Goes")
}
