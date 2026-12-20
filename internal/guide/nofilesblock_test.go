package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0682 crit. 6
func TestGuideKnowsNoFilesBlock(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, s := range corpus {
		if s.Source == "faq" && strings.Contains(s.Text, "## files") {
			t.Errorf("the FAQ entry %q still cites the files block", s.Title)
		}
	}
	got := guide.Search(corpus, "where do I start reading the code for a task", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Where do I start reading the code for a task?") || !strings.Contains(got[0].Text, "--doc result") {
		t.Fatalf("rank 1 is %+v, want the answer that reads a delivered result", got)
	}
}
