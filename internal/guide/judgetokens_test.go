package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0683 crit. 7
func TestGuideExplainsJudgeTokenCost(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I show the judge what each session cost in tokens", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I show the judge what each session cost in tokens?") || !strings.Contains(got[0].Text, "--ours-usage") {
		t.Fatalf("rank 1 is %+v, want the entry on the judge's token cost", got)
	}
}
