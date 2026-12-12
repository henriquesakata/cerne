package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0589 crit. 10: the question an agent would ask finds the entry that
// explains turning the feature flow off and on, first.
func TestGuideExplainsTurningTheFeatureFlowOff(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "como usar o cerne só como base de conhecimento, sem kanban", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "features.enabled false") || !strings.Contains(got[0].Text, "features.enabled true") {
		t.Fatalf("rank 1 = %+v, want the feature-flow entry", got)
	}
}
