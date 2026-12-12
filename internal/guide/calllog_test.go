package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0591 crit. 12: the question the owner would ask finds the entry that
// explains the Where the agents go wrong block, first.
func TestGuideExplainsAgentCallErrors(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "como vejo quais comandos do cerne os agentes erram", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "calllog.ndjson") || !strings.Contains(got[0].Text, "cerne guide") {
		t.Fatalf("rank 1 = %+v, want the call log entry", got)
	}
}
