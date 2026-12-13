package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// A human who asks to fix a delivery that is not what they wanted lands on the
// entry that keeps the card, with the amend, the revert and the two exits of a
// done card, ahead of the revert-steps entry.
// F-0612 crit. 9
func TestGuideAnswersAChangeRequestOnADelivery(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"the human asked to fix a delivery that is not what they wanted",
		"the user says the delivery is not what they wanted, should I open a new feature?",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" {
			t.Fatalf("%q: no FAQ entry first: %+v", q, got)
		}
		for _, want := range []string{"cerne feature amend", "--doc spec", "cerne feature revert", "--fixes", "cerne feature supersede <old> --by <new>"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: first entry %q lacks %q", q, got[0].Title, want)
			}
		}
	}
}
