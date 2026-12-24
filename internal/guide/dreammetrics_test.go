package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0731 crit. 14
func TestDreamMetricsQuestionsRankTheEntryFirst(t *testing.T) {
	for _, q := range []string{
		"how much did the dreaming cost",
		"what did the dreaming improve",
		"how many tokens did cerne dream spend",
		"where do I see what a dreaming pass cost and changed",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How much did dreaming cost, and what did it improve?") {
			t.Errorf("%q: rank 1 = %+v", q, got)
		}
	}
}
