package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0667 crit. 6: the owner's question finds the Skills block entry, first.
func TestGuideExplainsSkillUsage(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "quais skills os agentes usam de verdade?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "skilllog.ndjson") || !strings.Contains(got[0].Text, "cerne skill demote") {
		t.Fatalf("rank 1 = %+v, want the skill usage entry", got)
	}
}
