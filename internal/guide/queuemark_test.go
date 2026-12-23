package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// B-0159: the question about marking an approved card for later gets, in first
// place, the command and how to bind back to the card in progress.
func TestQueueMarkQuestionRanksTheEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I mark an approved card I will implement later", 1)
	if len(got) != 1 {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"--ref F-NNNN", "bind it back to the card in progress", `cerne work start "<description>"`} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("rank 1 %q lacks %q", got[0].Title, want)
		}
	}
}
