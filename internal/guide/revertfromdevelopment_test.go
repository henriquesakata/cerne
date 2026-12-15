package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// Asking how a card in development goes back to approved lands on the FAQ
// entry of the revert steps, which names that step, who may run it and the
// drag in cerne ui.
// F-0617 crit. 11
func TestGuideAnswersRevertFromDevelopment(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"how do I send a card in development back to approved", "card started by mistake back to Approved"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "In development to Approved") {
			t.Fatalf("%q: first result is %q (%s)", q, first.Title, first.Source)
		}
		for _, want := range []string{"`in_development` → `approved`", "an agent may run", "In development to Approved"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}
