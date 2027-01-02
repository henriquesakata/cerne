package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The star of a note and the rating of a note found by search are explained
// first, in Portuguese and in English; the question about the card's notes
// keeps its entry.
//
// F-0824 crit. 11
func TestGuideExplainsTheStar(t *testing.T) {
	for q, want := range map[string]string{
		"what is the star of a note?":                            "What is the star of a note?",
		"o que é a estrela de uma nota?":                         "What is the star of a note?",
		"can I rate a note I found by search?":                   "What is the star of a note?",
		"posso avaliar uma nota que achei na busca?":             "What is the star of a note?",
		"which notes helped on this card, and which were noise?": "Which notes helped on this card",
		"quais notas ajudaram neste card e quais foram ruído?":   "Which notes helped on this card",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.HasPrefix(got[0].Title, want) {
			t.Errorf("%s: rank 1 = %+v", q, got)
		}
	}
}

// The entry about a card's notes still says an epic takes no answer.
//
// F-0824 crit. 11
func TestGuideKeepsThatAnEpicTakesNoAnswer(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "which notes helped on this card, and which were noise?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "implemented or done card (no epic)") {
		t.Errorf("rank 1 = %+v", got)
	}
}
