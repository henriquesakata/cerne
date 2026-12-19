package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0655 crit. 6: the question about the provenance reminder after a complete
// gets the entry that says when it shows (also pinned in audit_questions.tsv).
func TestProvenanceReminderQuestionRanksTheEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "why does the provenance reminder show after feature complete", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Why does the provenance reminder show after feature complete?") ||
		!strings.Contains(got[0].Text, "web") {
		t.Fatalf("rank 1 = %+v", got)
	}
}
