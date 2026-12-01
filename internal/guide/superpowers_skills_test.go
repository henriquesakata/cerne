package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/skills"
)

// TestSuperpowersSkillsCiteOnlyExistingCommands: every `cerne …` span the
// optional skills teach names a real command and real flags, checked with
// the FAQ's detector.
func TestSuperpowersSkillsCiteOnlyExistingCommands(t *testing.T) {
	root := cli.Root()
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
