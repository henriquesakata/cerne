package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// F-0831 crit. 2, 15: the entry of approval by impact comes first for both
// questions, whole, with the definitions the agent reads.
func TestGuideExplainsApprovalByImpact(t *testing.T) {
	for _, q := range []string{"approval by impact", "quando um card precisa da aprovação de uma pessoa?"} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Approval by impact") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("%q: entry has %d characters, the guide prints 1200", q, n)
		}
		for _, want := range []string{"can be undone", "not structural", "never the spec's author", "reverting the code does not bring the previous state back",
			"deleting or converting data with no copy", "publishing or sending", "format or contract", "database, protocol, framework, service",
			"boundary between modules", "decision in force", "Not structural:", "In doubt", "--reversible yes|no", "--structural yes|no", "--why", "spec untouched"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: entry lacks %q:\n%s", q, want, got[0].Text)
			}
		}
	}
}

// F-0831 crit. 15: who approves cites the entry.
func TestGuideWhoApprovesCitesImpact(t *testing.T) {
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "Who approves a spec?", 1)
	if len(got) == 0 || !strings.Contains(got[0].Text, `cerne guide "approval by impact"`) || utf8.RuneCountInString(got[0].Text) > 1200 {
		t.Errorf("rank 1: %+v", got)
	}
}

// F-0831 crit. 8, 15: the entry says what the hand on a card means, and the
// question about the hand leads there without taking the clock's.
func TestGuideExplainsTheHandOnACard(t *testing.T) {
	for q, want := range map[string]string{
		"what does the blinking hand on a kanban card mean?": "Blinking hand on a card: a person's turn",
		"What does the clock on a kanban card mean?":         "a clock in the card's top right corner",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.Contains(got[0].Text, want) || utf8.RuneCountInString(got[0].Text) > 1200 {
			t.Errorf("%q: rank 1 lacks %q: %+v", q, want, got)
		}
	}
}
