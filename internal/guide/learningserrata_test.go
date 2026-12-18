package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0656 crit. 5: the question about an errata as triage gets the entry that says it does.
func TestLearningsErrataQuestionRanksTheEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "does a note errata count as triage of a card's learnings", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Does a note errata count as triage of a card's learnings?") ||
		!strings.Contains(got[0].Text, "cerne note link N-x --informs") {
		t.Fatalf("rank 1 = %+v", got)
	}
}
