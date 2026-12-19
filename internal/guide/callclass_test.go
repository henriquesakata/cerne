package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0665 crit. 5: a lint with findings is not an agent error, and the entry
// that says so names every class; the older entry lists the new classes too.
func TestGuideSaysFindingsAreNotAgentErrors(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	got := guide.Search(corpus, "lint com pendências conta como erro do agente?", 1)
	if len(got) != 1 {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, w := range []string{"findings", "duplicate", "conflict", "not-found", "stale-approval"} {
		if !strings.Contains(got[0].Text, w) {
			t.Fatalf("rank 1 lacks %q: %s", w, got[0].Text)
		}
	}
	if !strings.Contains(got[0].Text, "ran and answered") {
		t.Fatalf("rank 1 does not say findings are not an agent error: %s", got[0].Text)
	}
	old := guide.Search(corpus, "como vejo quais comandos do cerne os agentes erram", 1)
	if len(old) != 1 || !strings.Contains(old[0].Text, "calllog.ndjson") || !strings.Contains(old[0].Text, "not-found") {
		t.Fatalf("the call-errors question lost its entry or lacks not-found: %+v", old)
	}
}
