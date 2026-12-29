package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0763 crit. 19: the guide explains how to link a base, what the name in an
// id means and why a write to it is refused.
func TestGuideAnswersLinkedBases(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for q, want := range map[string]string{
		"how do I link another project's base":              "cerne backend link <name> <url>",
		"what does the name before the colon in an id mean": "plat:N-0136",
		"why is a write to a linked base id refused":        "read only",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, want) {
			t.Errorf("%q: the first answer is not the entry that says %q: %+v", q, want, got)
		}
	}
}

// F-0766 crit. 7: the guide explains how to cite a rule of another base.
func TestGuideAnswersCitingABase(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"how do I cite a rule of another base",
		"how do I cite a note of a linked base in my spec",
		"what does lint say when a cited rule of a linked base is superseded",
		"what is base-ref-not-in-force",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "[[plat:N-0136]]") {
			t.Errorf("%q: the first answer does not say how to cite: %+v", q, got)
		}
	}
}

// F-0765 crit. 1, 6: the guide explains the block of the linked bases in the
// task package and how to answer about its notes.
func TestGuideAnswersTheLinkedBlock(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"does cerne context bring the rules of a linked base",
		"what is the linked bases block in cerne context",
		"why does the task package show notes of another project",
		"how do I say a note of a linked base was noise",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "## linked bases") {
			t.Errorf("%q: the first answer is not about the block: %+v", q, got)
		}
	}
}

// F-0765 crit. 9: the guide says how to narrow a base and how to choose the
// list.
func TestGuideAnswersNarrowingABase(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"all notes of a linked base compete for the lines of cerne context",
		"how do I choose the components list of a linked base",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "meant for every app") {
			t.Errorf("%q: %+v", q, got)
		}
	}
}

// F-0767 crit. 15: the guide explains the two steps, marking and promoting.
func TestGuideAnswersPromoting(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for q, want := range map[string]string{
		"how do I mark a note as a candidate for a linked base":   "cerne note candidate <id> --for <base>",
		"this rule serves every project, not only this one":       "cerne note candidate <id> --for <base>",
		"how do I promote a note to a linked base":                "cerne note promote <id> --to <base>",
		"how do I take a rule of this project to the common base": "cerne note promote <id> --to <base>",
		"can an agent promote a note to the base":                 "cerne note promote <id> --to <base>",
		"note promote refused because the note has an erratum":    "cerne note promote <id> --to <base>",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, want) {
			t.Errorf("%q: the first answer is not the entry that says %q: %+v", q, want, got)
		}
	}
}
