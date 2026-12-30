package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0800 crit. 16: asking why a note that served another card came in the
// package finds, first, how it is chosen and what to do when it does not serve.
func TestSimilarCardNoteRanksFirst(t *testing.T) {
	for _, q := range []string{
		"por que esta nota, que serviu a outro card, veio no pacote?",
		"why did a note that served another card come in the package",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"title and the problem", "cites", "--helped", "--noise", "more than 8 notes", "cerne search"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
