package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0801 crit. 17
func TestGuideSaysWhenToRunEachPassOverTheNotes(t *testing.T) {
	for _, q := range []string{"com que frequência devo rodar o dreaming das notas?", "how often should I run the dreaming of the notes?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		for _, w := range []string{"cerne dream --notes --due", "cerne next", "dream.notes_due", "retire, merge or shorten", "a person accepts"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 lacks %q: %.300s", q, w, got[0].Title+" "+got[0].Text)
			}
		}
	}
}
