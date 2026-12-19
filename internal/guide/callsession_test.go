package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0664 crit. 7: the question about what the agent did after a failed call
// finds the entry that explains the three session items, first.
func TestGuideExplainsWhatAgentsDoAfterAnError(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "o que o agente fez depois de errar um comando do cerne?", 1)
	if len(got) != 1 {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, w := range []string{"Repeated error", "After a gate refusal", "cerne next"} {
		if !strings.Contains(got[0].Text, w) {
			t.Fatalf("rank 1 lacks %q: %s", w, got[0].Text)
		}
	}
}
