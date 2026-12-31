package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// TestGuideAnswersWhyANoteStoppedInEveryCard: the entry of the rejected note
// comes first, whole, in either language.
func TestGuideAnswersWhyANoteStoppedInEveryCard(t *testing.T) {
	// F-0815 crit. 12
	for _, q := range []string{"why did a note stop appearing in every card?", "por que uma nota parou de aparecer em todos os cards?"} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did a note stop appearing in every card") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("entry has %d characters, the guide prints 1200", n)
		}
		for _, want := range []string{"two delivered cards", "noise", "cerne note show", "--helped", "cerne note gist", "--all", "cerne search"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}
