package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0817 crit. 20: the entry says what the block shows now.
func TestGuideExplainsTheNotesPerCard(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "are the notes getting better", 1)
	if len(got) != 1 || !strings.Contains(got[0].Title, "notes base improving") {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"per card", "two lists", "a sentence saying what changed",
		"today's text in every week", "before the first answer", "cannot tell", "period selector", "at least 8 weeks", "tap a week", "entered and left"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("entry lacks %q", want)
		}
	}
}

// F-0737 crit. 11: asking whether the notes are getting better lands on the
// entry that teaches how to read the Dashboard's block.
func TestGuideAnswersWhetherTheNotesAreGettingBetter(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"o acervo de notas está melhorando?", "is the notes base improving?", "is the notes base getting better?", "are the notes better week after week?"} {
		got := guide.Search(corpus, q, 1)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Title, "notes base improving") {
			t.Errorf("%q: first result is %+v", q, got)
			continue
		}
		for _, want := range []string{"Notes, week by week", "Fewer notes", "no answer", "partial"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}
