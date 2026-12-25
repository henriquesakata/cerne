package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0748 crit. 14: asking how to say when a note holds finds the four
// conditions and how to choose one, first.
func TestNoteConditionsRankFirst(t *testing.T) {
	for _, q := range []string{"which condition do I give a note when I create it", "what do always and subject mean for a note, and when do I use edit or bash"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"`always`", "`subject`", "`edit:", "`bash:", "only a person"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
