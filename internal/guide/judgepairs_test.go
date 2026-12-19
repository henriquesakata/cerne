package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0657 crit. 7: the question about judging two Gauntlet pairs at once gets
// the entry that teaches judge-pack --pair in first place (the question is
// also pinned in audit_questions.tsv).
func TestJudgePairsQuestionRanksTheEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I judge two Gauntlet pairs at the same time", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I judge two Gauntlet pairs at the same time") ||
		!strings.Contains(got[0].Text, "judge-pack F-NNNN --pair") {
		t.Fatalf("rank 1 = %+v", got)
	}
}
