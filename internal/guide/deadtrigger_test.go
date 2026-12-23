package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0727 crit. 7: a note that never shows on an edit is answered first, the
// dead trigger as the first cause.
func TestGuideAnswersANoteThatNeverShowsOnEdit(t *testing.T) {
	q := "why does my note never show up when I edit the file"
	got := guide.Search(guide.Corpus(cli.Root()), q, 3)
	if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Title, "dead-trigger") {
		t.Fatalf("%q: first result is %+v", q, got)
	}
	dead, none, limit := strings.Index(got[0].Text, "dead trigger"), strings.Index(got[0].Text, "No trigger"), strings.Index(got[0].Text, "at most 3")
	if dead < 0 || none < dead || limit < none {
		t.Errorf("causes out of order or missing: %d %d %d\n%s", dead, none, limit, got[0].Text)
	}
}
