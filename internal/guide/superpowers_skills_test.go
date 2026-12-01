package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/skills"
)

// TestSuperpowersSkillsCiteOnlyExistingCommands: every `cerne …` span the
// optional skills teach names a real command, and every --flag in it is one
// that command has, checked with the FAQ's detector.
func TestSuperpowersSkillsCiteOnlyExistingCommands(t *testing.T) {
	root := cli.Root()
	// The detector reads each --flag of a span, past quoted arguments too.
	if got := faqProblems(root, "`cerne feature new \"<title>\" --context \"<why>\" --on-behalff \"<words>\"`"); len(got) != 1 || !strings.Contains(got[0], "--on-behalff") {
		t.Fatalf("detector on a span with a bad flag = %q, want the one flag", got)
	}
	n := 0
	for _, s := range skills.Optional() {
		texts := []string{s.Content}
		for _, r := range s.References {
			texts = append(texts, r.Content)
		}
		for _, text := range texts {
			n += strings.Count(text, "`cerne ")
			for _, p := range faqProblems(root, text) {
				t.Errorf("%s: %s", s.Name, p)
			}
		}
	}
	if n < 8 {
		t.Errorf("the optional skills cite %d cerne commands, want the flow they teach (at least 8)", n)
	}
}
