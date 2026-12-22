package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// Asking whether an agent may undo an approval lands on the revert entry, which
// says within the cut that only undoing an acceptance needs a person.
// F-0712 crit. 6
func TestGuideAnswersAgentRevertOfAnApproval(t *testing.T) {
	const q = "can an agent send an approved card back to candidate"
	got := guide.Search(guide.Corpus(cli.Root()), q, 1)
	if len(got) != 1 {
		t.Fatalf("%q: no result", q)
	}
	for _, want := range []string{"cerne feature revert <id>", "`approved` → `candidate`", "Only undoing an acceptance is a human act", "an agent may run the other three"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("%q: rank 1 %q lacks %q", q, got[0].Title, want)
		}
	}
}
