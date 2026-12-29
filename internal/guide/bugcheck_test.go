package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// F-0789 crit. 10: the check's entry comes first, whole.
func TestGuideExplainsTheBugCheck(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "check a bug an agent found", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Check a bug an agent found") {
		t.Fatalf("rank 1 is not the entry: %+v", got)
	}
	if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
		t.Errorf("entry has %d characters, the guide prints 1200", n)
	}
	for _, want := range []string{"fresh context", "did not find the bug", "card id and the code", "never the finder's reasoning",
		"Does it happen?", "Is it wrong?", "not a new wish?", "Already handled?", "verdict", "source", "what you ran, with its output",
		"in doubt", "unsure", "do not fix", "cerne feature start", "cannot start another agent", "ask a person"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q:\n%s", want, got[0].Text)
		}
	}
}

// F-0789 crit. 10: the entries that say a person approves name the exception.
func TestGuideEntriesNameTheBugException(t *testing.T) {
	for _, q := range []string{"Can an agent approve or accept on its own?", "A human reported a bug or a fix. Do I open a feature?"} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.Contains(got[0].Text, "gates.bug_check") {
			t.Errorf("%q: rank 1 does not name gates.bug_check: %+v", q, got)
		}
	}
}
