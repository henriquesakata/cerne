package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// Asking how to give up on a card lands on the FAQ entry of the reject, which
// names every state it works from.
// F-0711 crit. 8
func TestGuideAnswersRejectFromAnyState(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"how do I give up on a card that is already in development", "how do I cancel an approved feature nobody will build"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		if got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, "How do I give up on a card") {
			t.Fatalf("%q: first result is %q (%s)", q, got[0].Title, got[0].Source)
		}
		for _, want := range []string{"`candidate`, `approved`, `in_development` or `implemented`", "no human gate", "Reject button", "--force"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}
