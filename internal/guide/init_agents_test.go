package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersInitAgentsAndWorktreeGuide pins that the guide explains how
// init picks the agents and why a new worktree gets the authoring guide back.
func TestGuideAnswersInitAgentsAndWorktreeGuide(t *testing.T) {
	// F-0630 crit. 11
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	for _, tc := range []struct{ q, title, text string }{
		{"which agents does cerne init connect and how do I pick them", "which agents does cerne init connect", "--agents"},
		{"my agent created a card without a spec in a new worktree", "new worktree", "cerne skill install"},
	} {
		got := Search(corpus, tc.q, 1)
		if len(got) == 0 || !strings.Contains(got[0].Title, tc.title) {
			t.Errorf("%q: rank 1 is not the expected entry: %+v", tc.q, got)
			continue
		}
		if !strings.Contains(got[0].Text, tc.text) {
			t.Errorf("%q: answer lacks %q", tc.q, tc.text)
		}
	}
}
