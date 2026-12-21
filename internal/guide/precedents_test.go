package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestGuideAnswersPrecedents (F-0696 crit. 6): asked what happened in similar
// delivered cards, the guide answers with the precedents entry first.
func TestGuideAnswersPrecedents(t *testing.T) {
	// F-0696 crit. 6
	for _, q := range []string{
		"what happened in the cards similar to the one I am about to start?",
		"o que aconteceu nos cards parecidos com o que vou começar?",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "What happened in the cards similar") {
			t.Fatalf("%q: rank 1 is not the precedents entry: %+v", q, got)
		}
		for _, want := range []string{"cerne context <id>", "precedents", "not measured"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}
