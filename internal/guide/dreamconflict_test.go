package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0735 crit. 9
func TestGuideExplainsWhichOfTwoContradictingNotesHolds(t *testing.T) {
	for _, q := range []string{"duas notas se contradizem, qual vale?", "two notes contradict each other, which one holds?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		for _, w := range []string{"cerne dream --notes", "`conflict`", "cerne dream accept <n> --keep", "cerne dream reject", "what follows if it holds", "how to find out"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 lacks %q: %.300s", q, w, got[0].Title)
			}
		}
	}
}
