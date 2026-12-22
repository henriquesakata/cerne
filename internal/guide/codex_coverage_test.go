package guide

import (
	"strings"
	"testing"
)

// F-0662 (N-0060): what an agent asks about the Harness coverage answers with
// its entry first, which names the states, the counts and the commands.
func TestGuideCodexCoverageFirstSection(t *testing.T) {
	for _, q := range []string{
		"why does the harness screen say codex is not detected and how many of the gaps can I fix",
		"codex shows 16 artifacts and 97 gaps, what do I have to do",
		"what files does codex read in this project and are they installed",
	} {
		got := Search(Corpus(testTree()), q, 3)
		if len(got) == 0 {
			t.Fatalf("no section for %q", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "not detected in project") {
			t.Errorf("%q: first section = %q (%s), want the coverage FAQ entry", q, first.Title, first.Source)
			continue
		}
		for _, want := range []string{"installable", "unsupported", "from other surfaces", ".codex/hooks.json", "cerne hook install --provider codex", "cerne skill install --provider codex", "trust_level", "/hooks"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}
