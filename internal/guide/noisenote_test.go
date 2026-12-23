package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0730 crit. 7: asking whether noise retires a note ranks first the entry of
// the notes review, which says only a person decides; the authoring skill cites
// the cards' counts where it describes that review.
func TestNoiseOnSeveralCardsRanksFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "several cards said a note was noise, should it be retired?", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Several cards said a note was noise") {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"never a reason nor a proof", "cerne dream --notes", "only a person decides"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("rank 1 lacks %q within the cut: %s", want, got[0].Text)
		}
	}
	ref, err := os.ReadFile("../../skills/cerne-authoring/reference/notes-and-knowledge.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ref), "on how many cards it helped or was noise") {
		t.Error("the skill's reference does not cite the cards' counts of 'cerne dream --notes'")
	}
}
