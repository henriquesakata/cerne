package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0704 crit. 14: asking why a card cost so much finds its cost page, within
// the 1200 characters cerne guide prints.
func TestCardCostQuestionRanksFirst(t *testing.T) { // F-0704 crit. 14
	for _, q := range []string{"por que este card custou tanto", "why did this card cost so much"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"#/costs/F-NNNN", "median", "token type", "by activity", "review", "Details", "not measured"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q within the cut: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
