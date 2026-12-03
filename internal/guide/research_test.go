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
