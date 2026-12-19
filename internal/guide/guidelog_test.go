package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0666 crit. 6: the question about what the agents ask the guide finds the
// entry that explains the log, the lists and the limits, first.
func TestGuideExplainsGuideQuestionsLog(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "onde vejo o que os agentes perguntam ao guide?", 1)
	if len(got) != 1 {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, w := range []string{"querylog.ndjson", "Guide that did not help", "faq.md"} {
		if !strings.Contains(got[0].Text, w) {
			t.Fatalf("rank 1 lacks %q: %.200s", w, got[0].Text)
		}
	}
}

// F-0676 crit. 6: the question about what to fix first in the guide finds the
// same entry, and it says the new order and the two paths of a question with
// no section.
func TestGuideExplainsWhatToFixFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "o que corrigir primeiro no guide pela tela de uso?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Title, "What do the agents ask cerne guide?") {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, w := range []string{"did not help first", "cerne search", "no word of them"} {
		if !strings.Contains(got[0].Text, w) {
			t.Fatalf("rank 1 lacks %q: %.300s", w, got[0].Text)
		}
	}
}
