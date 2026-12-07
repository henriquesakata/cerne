package guide

import (
	"strings"
	"testing"
)

// F-0588 crit. 8: the question an agent asks when a doc footer reads
// "Written by unknown" answers with the FAQ entry on where the author comes
// from and how to fix a session cerne cannot name.
func TestGuideAnswersWrittenByUnknown(t *testing.T) {
	for _, q := range []string{
		"why does the doc footer say Written by unknown?",
		"document author recorded as unknown",
	} {
		got := Search(Corpus(testTree()), q, 3)
		if len(got) == 0 {
			t.Fatalf("no section for %q", q)
		}
		if first := got[0]; !strings.HasPrefix(first.Source, "faq") || !strings.Contains(first.Title, "Written by unknown") {
			t.Errorf("%q: first section = %q (%s), want the FAQ entry on Written by unknown", q, first.Title, first.Source)
		}
	}
}
