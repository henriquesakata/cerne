package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0658 crit. 6
func TestGuideSaysCompleteFindsTheDeliveryBranch(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "feature complete says no commit cites the card", 3)
	if len(got) == 0 || got[0].Source != "faq" {
		t.Fatalf("no FAQ entry first: %+v", got)
	}
	for _, want := range []string{"finds the branch by itself", "--ref"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("first entry %q lacks %q", got[0].Title, want)
		}
	}
}
