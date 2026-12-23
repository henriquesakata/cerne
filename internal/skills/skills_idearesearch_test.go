package skills_test

import (
	"os"
	"strings"
	"testing"
)

// F-0718 crit. 5: the research reference asks for the strategy tested and for
// the untested ones, and the ideas reference points at it.
func TestResearchReferenceAsksForTheStrategy(t *testing.T) {
	for file, wants := range map[string][]string{
		"research.md":       {"the strategy you tested", "strategies you did not test that could change the result", "--informs I-NNNN"},
		"ideas-pendings.md": {"Testing an idea", "--informs I-NNNN"},
	} {
		b, err := os.ReadFile("../../skills/cerne-authoring/reference/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
}
