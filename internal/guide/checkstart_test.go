package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// F-0821 crit. 9: the guide teaches the announcement, whole, in the entry that
// comes first for each question.
func TestGuideTeachesTheAnnouncement(t *testing.T) {
	for q, wants := range map[string][]string{
		"check a bug an agent found": {"bug verify <id> --start", "optional", "open it anyway"},
		"spec review":                {"spec review <id> --start", "optional", "open the critic anyway"},
		"magnifying glass on a card": {"--start", "4 h", "After 1 h", "bell does not"},
		"why am I reminded at the end of the turn of a bug waiting for its check": {"`--start`", "1 h"},
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 {
			t.Fatalf("%q: no answer", q)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("%q: %d characters, the guide prints 1200", q, n)
		}
		for _, want := range wants {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: %q lacks %q:\n%s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
