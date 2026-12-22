package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0704 crit. 14: asking why a card cost so much finds its cost page, within
// the 1200 characters cerne guide prints.
func TestCardCostQuestionRanksFirst(t *testing.T) { // F-0704 crit. 14
	for _, q := range []string{"por que este card custou tanto", "why did this card cost so much"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"#/costs/F-NNNN", "median", "token type", "by activity", "review", "Details", "not measured"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q within the cut: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}

// F-0705 crit. 8: asking whether a card's cost holds everything the session
// spent finds the entry that explains the page's two sentences.
func TestCardCostLeftOutRanksFirst(t *testing.T) { // F-0705 crit. 8
	for _, q := range []string{"o custo deste card inclui tudo o que a sessão gastou?", "does this card's cost include everything the session spent?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"Outside this cost", "other work", "No spend of the TL (main), the main thread, was bound to this card", "not measured"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q within the cut: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}

// F-0706 crit. 15: asking which works spent the most outside the cards finds
// the entry of the Works tab, within the 1200 characters cerne guide prints.
func TestCostliestWorksRanksFirst(t *testing.T) { // F-0706 crit. 15
	for _, q := range []string{"quais trabalhos gastaram mais fora dos cards", "which works spent the most outside the cards"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%q: no answer", q)
		}
		for _, want := range []string{"#/costs?view=work", "Most expensive works", "Spend by model", "week of close", "Works with a cost record", "not measured"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q within the cut: %s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}
