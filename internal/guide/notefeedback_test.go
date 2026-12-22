package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// TestGuideAnswersWhichNotesHelped (F-0710 crit. 7): asked which notes helped
// and which were noise, the guide answers with the entry first, whole.
func TestGuideAnswersWhichNotesHelped(t *testing.T) {
	// F-0710 crit. 7
	for _, q := range []string{
		"which notes helped on this card and which were noise?",
		"how do I say a note was noise for this task?",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Which notes helped on this card") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("entry has %d characters, the guide prints 1200", n)
		}
		for _, want := range []string{"cerne note feedback", "--helped", "--noise", "cerne note show", "cerne feature complete"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}
