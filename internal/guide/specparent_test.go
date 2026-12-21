package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersSpecCheckParent (F-0695 crit. 4): asked how to know before
// registering whether a card under an epic should be a task, the guide answers
// first with the entry that names spec check --parent.
func TestGuideAnswersSpecCheckParent(t *testing.T) {
	// F-0695 crit. 4
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "how do I know before registering whether a card under an epic should be a task?", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "How do I know before registering whether a card under an epic should be a task") {
		t.Fatalf("rank 1 is not the spec check --parent entry: %+v", got)
	}
	if !strings.Contains(got[0].Text, "spec check --file spec.md --parent") {
		t.Errorf("answer does not name spec check --parent: %s", got[0].Text)
	}
}
