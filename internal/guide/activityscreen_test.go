package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0835 crit. 17: the screen and the goal are one answer, in both languages.
func TestActivityScreenQuestionRanksFirst(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"como vejo o que cada agente está fazendo e quanto falta?",
		"how do I see what each agent is doing and how much is left?",
		"how do I give a work a goal?",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 {
			t.Fatalf("no answer for %q", q)
		}
		for _, want := range []string{"#/activity", "cerne work link W-NNNN --goal", "two hours"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("rank 1 for %q (%s) lacks %q", q, got[0].Title, want)
			}
		}
	}
}
