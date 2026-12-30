package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0799 crit. 11: asking why a note with a trigger did not come in the package
// finds, first, that it waits for its file or command, and what brings it.
func TestMomentNoteRanksFirst(t *testing.T) {
	for _, q := range []string{
		"por que uma nota com gatilho não veio no pacote?",
		"why did a note with a trigger not come in the package",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"waits for its moment", "with or without a plan", "helped", "--all", "cerne note list --when edit", "cerne note list --when bash"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
