package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersCriticNeedsNoPush (F-0694 crit. 3): asked whether a push is
// needed after gauntlet critic, the guide answers first with the entry that
// says no and describes the critic's own pull and send.
func TestGuideAnswersCriticNeedsNoPush(t *testing.T) {
	// F-0694 crit. 3
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "do I need to run push after gauntlet critic?", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Do I still need to pull before recording the judge's round or a critic pass") {
		t.Fatalf("rank 1 is not the record/critic sync entry: %+v", got)
	}
	for _, want := range []string{"No.", "cerne gauntlet critic", "--no-push"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}

// F-0788 crit. 6: asked how to record a minor, the guide answers first with
// the command and the four rules.
func TestGuideAnswersMinorFinding(t *testing.T) {
	// F-0788 crit. 6
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "how do I record a minor finding of the critic", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "How do I record a minor finding of the critic?") {
		t.Fatalf("rank 1 is not the minor entry: %+v", got)
	}
	for _, want := range []string{"--minors", "--minor-limit", "| proof:", "whole scenario", "partial fix", "in one line", "`blocker` and `important`"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
