package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// Asking whether a Jira status can approve the card lands on the FAQ entry of
// the tracker gate, which names the setting, the record field and the sync.
// F-0567 crit. 12
func TestGuideAnswersTheTrackerGate(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"approve from jira", "can moving the issue in Jira approve the card"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "Jira") {
			t.Fatalf("%q: first result is %q (%s)", q, first.Title, first.Source)
		}
		for _, want := range []string{`approve = "tracker"`, "approved_statuses", "cerne mirror sync"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}

// Asking about an idea approved later in Jira lands on the F-0570 entry.
func TestGuideAnswersTheIdeaPromotion(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "idea approved in jira later becomes a card", 3)
	if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "promotes the idea to a card") || strings.Contains(got[0].Text, "One delivery") {
		t.Fatalf("first result = %+v, want the FAQ entry on the idea promotion", got)
	}
}
