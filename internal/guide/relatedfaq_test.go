package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0647 crit. 15: the question an agent would ask, without the feature's name,
// gets the FAQ entry of the related list and --link at rank 1.
func TestGuideAnswersRelatedIdeasAndPendings(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I link related ideas and pendings when I create a card", 1)
	if len(got) != 1 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, "How do I link related ideas and pendings") {
		t.Fatalf("rank 1 = %+v", got)
	}
}
