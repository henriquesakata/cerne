package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersDreamDeliveredCards (F-0698 crit. 9): asked how to turn the
// lesson that repeats across the results of several cards into a note, the
// guide answers first with the entry on cards in cerne dream.
func TestGuideAnswersDreamDeliveredCards(t *testing.T) {
	// F-0698 crit. 9
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "how do I turn the lesson that repeats across the results of several cards into a note?", 1)
	if len(got) == 0 || !strings.Contains(got[0].Text, "dream.delivered_cards") {
		t.Fatalf("rank 1 is not the delivered-cards entry: %+v", got)
	}
	for _, want := range []string{"--cards-since", "card:", "informs", "cerne feature learnings", "tokens"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
