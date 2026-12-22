package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0703 crit. 16: asking which cards spent too much finds the costs screen,
// within the 1200 characters cerne guide prints.
func TestCostsScreenQuestionRanksFirst(t *testing.T) { // F-0703 crit. 16
	got := guide.Search(guide.Corpus(cli.Root()), "quais cards gastaram mais que o normal", 1)
	if len(got) != 1 || !strings.Contains(got[0].Title, "Where to look") && !strings.Contains(got[0].Text, "Where to look") {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"#/costs", "3×", "every card", "Details", "cerne cost F-NNNN --stamp"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("rank 1 lacks %q within the cut: %s", want, got[0].Text)
		}
	}
}
