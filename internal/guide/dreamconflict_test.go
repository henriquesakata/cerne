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

// F-0740 crit. 11
func TestGuideExplainsEachTextInItsCase(t *testing.T) {
	for _, q := range []string{
		"two notes contradict each other but each holds in one case",
		"duas notas se contradizem, mas cada uma vale num caso",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		for _, w := range []string{"cerne dream accept <n> --keep both", "one commit", "the case in which it holds", "the commands that record it"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 lacks %q: %.300s", q, w, got[0].Title)
			}
		}
	}
}
