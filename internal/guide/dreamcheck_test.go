package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0736 crit. 8
func TestGuideExplainsTheCheckARuleCouldBe(t *testing.T) {
	for _, q := range []string{"esta regra podia ser um teste?", "could this rule be a test?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		for _, w := range []string{"cerne dream --notes", "`check`", "cerne dream accept", "candidate card", "note stays"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 lacks %q: %.300s", q, w, got[0].Title)
			}
		}
	}
}
