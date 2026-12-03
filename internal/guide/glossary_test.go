package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0550 crit. 15: asking about the glossary, in English or in pt-BR, lands on
// the entry that teaches how to register a term and how to swap it.
func TestGuideAnswersGlossary(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"glossary", "glossário"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if !strings.HasPrefix(first.Source, "reference") || !strings.Contains(first.Title, "Glossary") {
			t.Errorf("%q: first result is %q (%s), want the skill's glossary section", q, first.Title, first.Source)
		}
		for _, want := range []string{"--component glossary", "--gist", "--forbid", "note supersede"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: first result %q lacks %q", q, first.Title, want)
			}
		}
	}
}
