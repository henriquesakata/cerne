package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// A card completed under the merge gate whose PR a human will merge: the guide
// answers with the close entry, which teaches the background wait, the record
// after the merge and --mr on the complete.
// F-0607 crit. 7
func TestGuideAnswersClosingUnderMergeGate(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "I completed a card and a human will merge its PR: what do I run now?", 3)
	if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Title, "close a feature") {
		t.Fatalf("first result = %+v", got)
	}
	for _, want := range []string{"human merge", "feature wait <F-id> --for done", "background", "--merged", "complete <F-id> --mr"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("entry lacks %q", want)
		}
	}
}
