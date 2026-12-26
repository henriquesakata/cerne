package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/lint"
)

// F-0754 crit. 16: the mark, when to use (ci) and how to write the message.
func TestGuideExplainsTheMarkOfACheck(t *testing.T) {
	for _, q := range []string{"how do I mark a check that enforces a note", "o que é " + lint.EnforceMarkWord, "how do I mark a test that covers a note", "como marco o teste que cobre uma nota?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		for _, w := range []string{"`" + lint.EnforceMarkWord + " N-NNNN`", "`(ci)`", "what is wrong", "how to fix it", "the id of the note", "cerne note check"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 lacks %q: %.200s", q, w, got[0].Title)
			}
		}
	}
}
