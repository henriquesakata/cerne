package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0829 crit. 14: asking which model and effort is cheaper in each role finds
// the block and the command, within the 1200 characters cerne guide prints.
func TestCostPerRoleQuestionRanksFirst(t *testing.T) { // F-0829 crit. 14
	for _, q := range []string{"qual modelo e esforço sai mais barato em cada papel", "which model and effort is cheapest in each role"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"#/costs", "Model and effort per role", "cerne cost compare --role", "rework"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q within the cut: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
