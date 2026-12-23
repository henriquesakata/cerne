package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0728 crit. 9: a key turned on in one worktree and off in another is
// answered first.
func TestGuideAnswersASettingOffInAnotherWorktree(t *testing.T) {
	q := "I turned a setting on and another worktree says it is off"
	got := guide.Search(guide.Corpus(cli.Root()), q, 3)
	if len(got) == 0 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, q) {
		t.Fatalf("%q: first result is %+v", q, got)
	}
}
