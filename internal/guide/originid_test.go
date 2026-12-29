package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0791 crit. 13
func TestGuideExplainsTheOriginPrefix(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"what does origin:N-0006 mean in a note",
		"show says the document belongs to the project the note came from",
		"promoted note ids origin: prefix",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		for _, want := range []string{"origin:N-0006", "the project the note came from"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: first result %q (%s) lacks %q", q, got[0].Title, got[0].Source, want)
			}
		}
	}
}
