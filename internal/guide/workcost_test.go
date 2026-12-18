package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0646 crit. 8: the entry keeps rank 1 after the quick-lookup threshold.
// F-0614 crit. 11: the two questions an agent would ask about the cost of work
// with no feature land on the entry that explains it, at rank 1.
func TestWorkCostQuestionsRankTheEntryFirst(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"how do I record the token cost of a research or troubleshooting with no feature",
		"como gravar o custo de uma pesquisa sem feature",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, "How do I record the token cost of a research or troubleshooting") {
			t.Errorf("%q: rank 1 = %+v", q, got)
		}
	}
}
