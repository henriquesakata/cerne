package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0746 crit. 11: the guide says why the search leaves something out and how
// to bring it back.
func TestGuideExplainsSearchHistory(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"why does the search not show a superseded decision", "abandoned results left out", "how do I search the history"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || !strings.Contains(got[0].Text, "`--history` brings them") {
			t.Errorf("%q: first is %+v", q, got[:min(len(got), 1)])
		}
	}
}
