package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0747 crit. 10: asking what to do with a learning a note already says finds
// the flag, and when to use it, within the text cerne guide prints.
func TestLearningANoteAlreadySaidRanksFirst(t *testing.T) { // F-0747 crit. 10
	for _, q := range []string{"o aprendizado do card já estava numa nota, o que faço na triagem", "a learning of the card was already in a note, how do I triage it"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"--covered-by", "before the card started", "erratum"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
