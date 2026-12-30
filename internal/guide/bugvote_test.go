package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// F-0802 crit. 9: two entries, each first for its own question and whole.
func TestGuideExplainsTheSecondVote(t *testing.T) {
	for q, c := range map[string]struct {
		title string
		wants []string
	}{
		"check a bug an agent found": {"Check a bug an agent found",
			[]string{"--handled-by", "do not read the card's earlier checks"}},
		"an independent check did not confirm the bug": {"An independent check did not confirm the bug",
			[]string{"second vote", "blind", "do not tell", "cerne feature reject", "a person decides", "cerne idea new"}},
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, c.title) {
			t.Fatalf("%q: rank 1 is not %q: %+v", q, c.title, got)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("%q: %d characters, the guide prints 1200", q, n)
		}
		for _, want := range c.wants {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: answer lacks %q:\n%s", q, want, got[0].Text)
			}
		}
	}
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "How do I give up on a card? How do I cancel or drop a bug nobody will finish?", 1)
	if len(got) == 0 || !strings.Contains(got[0].Text, "gates.bug_check") {
		t.Errorf("the give up entry does not say the lock: %+v", got)
	}
}
