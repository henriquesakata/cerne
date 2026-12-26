package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0584 crit. 5: the two questions of the spec's Problem find their FAQ entry
// at rank 1 over the whole corpus, with the titles of those two entries and
// of the entry that competes with the second as they were on main at
// 3caaf5df4, before the F-0583 rounds grafted the auditors' words onto them
// (the competitor's graft holds the second question's words; amended spec,
// owner's choice "Idf + held-out decide", 2026-12-07). Only these titles
// change, so this measures the ranking, not the graft.
func TestGuideProblemCasesWithoutTitleGrafts(t *testing.T) {
	type swap struct{ titleStart, oldTitle string }
	competitor := swap{
		"Can moving the issue in Jira approve the card?",
		"Can moving the issue in Jira approve the card? How does approve from Jira (approve = \"tracker\") work?",
	}
	cases := []struct {
		question, titleStart, oldTitle string
	}{
		{
			question:   "How do I finish a parent group of features when its criteria are covered by the child features?",
			titleStart: "How does an epic criterion count as tested?",
			oldTitle:   "How does an epic criterion count as tested? Why does `cerne feature complete` on an epic ask for E-NNNN marks, and how do I avoid remarking the children's tests?",
		},
		{
			question:   "Why did my idea get promoted by itself during a tracker sync, and when does the card get approved?",
			titleStart: "An issue came in as an idea and was approved in Jira later",
			oldTitle:   "An issue came in as an idea and was approved in Jira later: does it become a card?",
		},
	}
	corpus := guide.Corpus(cli.Root())
	swaps := []swap{competitor}
	for _, c := range cases {
		swaps = append(swaps, swap{c.titleStart, c.oldTitle})
	}
	for _, c := range swaps {
		found := 0
		for i := range corpus {
			if corpus[i].Source == "faq" && strings.HasPrefix(corpus[i].Title, c.titleStart) {
				corpus[i].Title = c.oldTitle
				found++
			}
		}
		if found != 1 {
			t.Fatalf("%d FAQ entries start with %q, want 1", found, c.titleStart)
		}
	}
	for _, c := range cases {
		got := guide.Search(corpus, c.question, 3)
		if len(got) == 0 || got[0].Title != c.oldTitle {
			var ts []string
			for _, s := range got {
				ts = append(ts, "["+s.Source+"] "+s.Title)
			}
			t.Errorf("%q: rank 1 is not the entry it asks about; got:\n  %s", c.question, strings.Join(ts, "\n  "))
		}
	}
}

// F-0742 crit. 13: the guide explains what to do when nothing in force covers
// a search, and how to give a note its questions.
func TestGuideNothingInForceAndNoteQuestions(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for question, titleStart := range map[string]string{
		"search says nothing in force covers this":  "The search says nothing in force answers it",
		"how do I add the questions a note answers": "How do I add the questions a note answers",
		// F-0750 crit. 11
		"what does the loosely related group in the search mean": "What does `In force, loosely related` mean",
		"how do I give questions to a decision or a runbook":     "How do I add the questions a note answers",
		// F-0756 crit. 8
		"how do I read the answer of cerne search":  "How do I read the answer of `cerne search`",
		"em que ordem a busca mostra os resultados": "How do I read the answer of `cerne search`",
		// F-0762 crit. 5
		"desligar o workflow no GitHub reprova a verificação?":  "Does a rare hole fail the check",
		"does disabling the workflow on GitHub fail the check?": "Does a rare hole fail the check",
		// F-0759 crit. 12
		"um furo raro reprova a verificação?": "Does a rare hole fail the check",
		"does a rare hole fail the check?":    "Does a rare hole fail the check",
		// F-0757 crit. 12
		"por que a conferência reprovou se ninguém errou?": "Why did `cerne note check` fail the check",
		"why did the check fail if nobody made a mistake?": "Why did `cerne note check` fail the check",
	} {
		if got := guide.Search(corpus, question, 1); len(got) == 0 || !strings.HasPrefix(got[0].Title, titleStart) {
			t.Errorf("%q: rank 1 is not %q; got %v", question, titleStart, got)
		}
	}
}
