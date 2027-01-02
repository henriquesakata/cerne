package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0836 crit. 13: where each model spends is one answer, in both languages.
func TestCostFlowQuestionRanksFirst(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"onde cada modelo gasta mais",
		"where does each model spend the most?",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 {
			t.Fatalf("no answer for %q", q)
		}
		for _, want := range []string{"Where each model spent", "#/costs", "stays out whole"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("rank 1 for %q (%s) lacks %q", q, got[0].Title, want)
			}
		}
	}
}
