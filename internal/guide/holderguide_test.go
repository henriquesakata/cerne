package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0650 crit. 8: the question an agent asks before resuming a card ranks the
// entry that says what next and show print, the work start warning and the
// complete refusal first.
func TestGuideAnswersWhoHoldsAnInProgressCard(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I know whether another session is on an in-progress card?", 1)
	if len(got) != 1 {
		t.Fatal("no section for the question")
	}
	for _, want := range []string{"cerne next", "cerne show", "held by", "holders", "work start", "confirm with whoever holds it", "ErrActiveWorkElsewhere", "--force"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("first section (%s) does not say %q:\n%s", got[0].Title, want, got[0].Text)
		}
	}
}

// F-0674 crit. 10: the question about an approved card another session planned
// ranks the same entry first, and the entry covers the queue, the start refusal,
// the handoff and --force.
func TestGuideAnswersWhoPlannedAnApprovedCard(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "como sei se um card aprovado já foi planejado por outra sessão?", 1)
	if len(got) != 1 {
		t.Fatal("no section for the question")
	}
	for _, want := range []string{"READY TO START", "held by", "feature start", "ErrActiveWorkElsewhere", "cerne work handoff", "--force"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("first section (%s) does not say %q:\n%s", got[0].Title, want, got[0].Text)
		}
	}
	if !strings.HasPrefix(got[0].Title, "How do I know whether another session is on an in-progress card?") {
		t.Errorf("rank 1 is %q", got[0].Title)
	}
}
