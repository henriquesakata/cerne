package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0615 crit. 6: both questions rank the knowledge-init entry first, and it
// says how to undo what --knowledge turned off and on.
func TestGuideExplainsWhatKnowledgeInitTurnsOff(t *testing.T) {
	for _, q := range []string{
		"does a knowledge project start with the gauntlet off",
		"projeto de conhecimento nasce sem gauntlet",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "start a knowledge-only project") && !strings.Contains(got[0].Text, "cerne init --knowledge") ||
			!strings.Contains(got[0].Text, "criterion_tests true") || !strings.Contains(got[0].Text, "work_gate") {
			t.Errorf("%q: rank 1 = %+v", q, got)
		}
	}
}
