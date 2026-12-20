package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0680 crit. 6: the guide answers where to start reading the code from the
// FAQ entry of the files block, and that entry says a rare component counts more.
func TestGuideSaysTheFilesBlockFavoursARareComponent(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "which files should I read first for a task, and why does a rare component count more", 1)
	if len(got) != 1 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, "Where do I start reading the code for a task?") {
		t.Fatalf("rank 1 is %+v, want the files FAQ entry", got)
	}
	if !strings.Contains(got[0].Text, "a rare component of the task counts more than one nearly every feature has") {
		t.Fatalf("the entry does not say it:\n%s", got[0].Text)
	}
}
