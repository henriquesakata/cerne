package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0755
func TestGuideExplainsHowToAcceptEveryProposalAtOnce(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"how do I accept several dreaming proposals at once in cerne ui",
		"select all the proposals waiting for my decision",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || !strings.Contains(got[0].Text, "**Select all**") {
			t.Errorf("%q: first entry = %+v", q, got)
		}
	}
}
