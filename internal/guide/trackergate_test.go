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
