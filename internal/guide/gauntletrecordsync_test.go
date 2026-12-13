package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The question an agent asks without the feature's name lands on the entry
// that says record pulls before and sends after.
// F-0610 crit. 9
func TestGuideAnswersGauntletRecordSync(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	got := guide.Search(corpus, "do I still need to pull before recording the judge's round and push after?", 3)
	if len(got) == 0 || got[0].Source != "faq" {
		t.Fatalf("no faq result: %+v", got)
	}
	for _, want := range []string{"--no-push", "only the result", "nothing recorded"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("rank 1 %q lacks %q", got[0].Title, want)
		}
	}
}
