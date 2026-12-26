package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0548 crit. 13: asking about research, in either language, lands on the
// entry that teaches the two moves: look for earlier research, then record.
func TestGuideAnswersResearch(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"research", "pesquisa", "contraprova"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "research") {
			t.Fatalf("%q: first result is %q", q, first.Title)
		}
		for _, want := range []string{"cerne search", "cerne research list", "cerne research new", "--sources", "--follows", "Gaps"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}

// F-0751 crit. 8: correcting a research lands on the entry that tells an
// erratum from a new research.
func TestGuideAnswersResearchErrata(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"how do I correct a research", "a research has a wrong fact, how do I fix it"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		for _, want := range []string{"cerne research errata Q-NNNN", "--follows Q-NNNN:contradicts"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: first is %q, lacks %q", q, got[0].Title, want)
			}
		}
	}
}
