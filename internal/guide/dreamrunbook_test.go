package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0734 crit. 9
func TestGuideExplainsHowANoteBecomesARunbook(t *testing.T) {
	for _, q := range []string{"esta nota é um passo a passo, vira runbook?", "this note is a step by step, can it become a runbook?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		for _, w := range []string{"cerne dream --notes", "`runbook`", "cerne dream accept", "cerne runbook run"} {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 lacks %q: %.300s", q, w, got[0].Title)
			}
		}
	}
}
