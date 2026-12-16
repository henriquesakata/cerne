package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0622 crit. 8: an agent that asks what "(not reviewed)" next to a note
// means gets the entry that explains the mark and how a person reviews, first.
func TestGuideExplainsTheUnreviewedMark(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "what does (not reviewed) next to a note mean", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "cerne note keep") || !strings.Contains(got[0].Text, "--unreviewed") {
		t.Fatalf("rank 1 = %+v, want the unreviewed mark entry", got)
	}
}
