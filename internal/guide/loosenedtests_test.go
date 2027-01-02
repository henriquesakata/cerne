package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// F-0833 crit. 13: the answer about the bundle names the block of loosened
// tests, and the block has its own answer, with what a signal is owed.
func TestGuideSaysTheBundleShowsLoosenedTests(t *testing.T) {
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	for query, want := range map[string]string{
		"what goes into the critic's bundle": "; loosened tests; ",
		"what is a test gone":                "a name declared in a test file",
		"loosened tests block":               "a signal the critic reports gets a disposition like any other finding",
	} {
		if text := Search(corpus, query, 1)[0].Text; !strings.Contains(text, want) {
			t.Errorf("%s: answer lacks %q:\n%s", query, want, text)
		}
	}
}
