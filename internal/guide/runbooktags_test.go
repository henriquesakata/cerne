package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0808 crit. 5
func TestGuideExplainsATaggedRunbook(t *testing.T) {
	for _, q := range []string{"how do I create a runbook with a component tag", "tag a runbook when I create it", "como crio um runbook já com tema?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: no answer", q)
		}
		if !strings.Contains(got[0].Text, "cerne runbook new \"<title>\" --facet <f> --component <c> --file <body.md>") {
			t.Errorf("%s: rank 1 does not teach the one command: %.200s", q, got[0].Title)
		}
	}
}
