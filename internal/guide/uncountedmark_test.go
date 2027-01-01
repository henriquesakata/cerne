package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0818 crit. 13: the guide answers, in both languages, why a rule with a
// check still arrives as text.
func TestGuideAnswersWhyACheckedRuleStillArrives(t *testing.T) {
	for _, q := range []string{
		"why does a rule with a check still reach the agent?",
		"por que uma regra com verificação ainda chega ao agente?",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "Marked, but still delivered as text") {
			t.Errorf("%q: rank 1 = %+v", q, got)
		}
	}
}
