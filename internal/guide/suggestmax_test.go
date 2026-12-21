package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersWhyThreeNotes (F-0700 crit. 7): asked why the binding point
// showed only 3 notes and where the rest is, the guide answers with the new
// entry first.
func TestGuideAnswersWhyThreeNotes(t *testing.T) {
	// F-0700 crit. 7
	for _, q := range []string{
		"why did the binding point show only 3 notes and where is the rest?",
		"why does feature start list so few notes?",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did the binding point show only 3 notes") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		for _, want := range []string{"notes.suggest_max", "cerne context <id>"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}
