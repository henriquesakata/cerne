package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0668 crit. 5: the question the owner would ask finds the entry that
// explains the What cerne puts in the prompt block, first.
func TestGuideExplainsHookText(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "quanto texto o cerne põe no prompt do agente?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "hooklog.ndjson") {
		t.Fatalf("rank 1 = %+v, want the hook text entry", got)
	}
}
