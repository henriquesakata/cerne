package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0763 crit. 19: the guide explains how to link a base, what the name in an
// id means and why a write to it is refused.
func TestGuideAnswersLinkedBases(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for q, want := range map[string]string{
		"how do I link another project's base":              "cerne backend link <name> <url>",
		"what does the name before the colon in an id mean": "plat:N-0136",
		"why is a write to a linked base id refused":        "read only",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, want) {
			t.Errorf("%q: the first answer is not the entry that says %q: %+v", q, want, got)
		}
	}
}
