package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// TestGuideAnswersWhyANoteStoppedInTheEpic (F-0717 crit. 8): the entry comes
// first, whole, and says how to bring the note back.
func TestGuideAnswersWhyANoteStoppedInTheEpic(t *testing.T) {
	// F-0717 crit. 8
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "why did a note stop being suggested on the next card of the epic?", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did a note stop being suggested") {
		t.Fatalf("rank 1 is not the entry: %+v", got)
	}
	if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
		t.Errorf("entry has %d characters, the guide prints 1200", n)
	}
	for _, want := range []string{"cerne note feedback", "--helped", "cerne context", "[[N-NNNN]]", "Left out", "same context", "cited file or component", "a link has no such group", "30 days", "epic"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
