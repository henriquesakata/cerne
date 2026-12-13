package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0604 crit. 8: the question an agent asks about the unanswered searches
// gets the cerne gaps entry first, ahead of the usage-screen entry.
func TestGapsQuestionRanksTheGapsEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "quais perguntas os agentes fizeram que a base não respondeu", 1)
	if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "cerne gaps") {
		t.Fatalf("rank 1 = %+v, want the FAQ entry that explains cerne gaps", got)
	}
}
