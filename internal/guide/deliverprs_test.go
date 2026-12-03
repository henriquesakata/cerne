package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// Asking about a delivery in more than one PR, or a PR recorded by mistake,
// lands on the FAQ entry that says deliver adds, --replace corrects and the
// merge gate waits for every PR (F-0554).
func TestGuideAnswersDeliveryInSeveralPRs(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"delivery in two PRs",
		"second cerne feature deliver replaced the first PR",
		"fix a PR recorded by mistake with deliver",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "two or more PRs") {
			t.Fatalf("%q: first result is %q (%s)", q, first.Title, first.Source)
		}
		for _, want := range []string{"cerne feature deliver", "--replace", "## Entrega", "every recorded PR"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}
