package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0684 crit. 7: the owner's question finds the Tools block entry, first.
func TestGuideExplainsToolUsage(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "quais ferramentas cada agente mais chama?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "toollog.ndjson") {
		t.Fatalf("rank 1 = %+v, want the tool usage entry", got)
	}
}
