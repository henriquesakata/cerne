package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0774 crit. 7: the guide answers the question with the step first.
func TestGuideAnswersWhatTheProjectKnowsBeforeASpec(t *testing.T) {
	const q = "what does the project already know before I write a spec"
	got := guide.Search(guide.Corpus(cli.Root()), q, 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "cerne context --about") || !strings.Contains(got[0].Text, "2 to 4 short questions") {
		t.Fatalf("%q: %+v", q, got)
	}
}
