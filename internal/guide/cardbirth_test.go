package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersCardBirthReminder (F-0634 crit. 9): asked why cerne keeps
// the turn going after a card was created, the guide answers with the
// incomplete-card entry first: what counts, how to complete, how to turn off.
func TestGuideAnswersCardBirthReminder(t *testing.T) {
	// F-0634 crit. 9
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "why does cerne keep my turn going after I created a card", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why does cerne keep my turn going after I created a card") {
		t.Fatalf("rank 1 is not the incomplete-card entry: %+v", got)
	}
	for _, want := range []string{"approve <id> --check", "open clarification", "hooks.card_birth_reminder"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
