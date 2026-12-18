package skills

import (
	"os"
	"strings"
	"testing"
)

// TestLifecycleTellsThePRCarriesTheCriteria pins that the guide tells whoever
// opens a card's PR to put the card id in the title and the spec's numbered
// criteria in the description, where Copilot code review reads them.
func TestLifecycleTellsThePRCarriesTheCriteria(t *testing.T) {
	// F-0639 crit. 4
	life := references(t)["lifecycle.md"]
	for _, want := range []string{"Acceptance criteria", "cerne show <id> --doc spec", "title"} {
		if !strings.Contains(life, want) {
			t.Errorf("lifecycle.md lacks %q", want)
		}
	}
	b, err := os.ReadFile("../../skills/cerne-authoring/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Acceptance criteria") || !strings.Contains(string(b), "card id in its title") {
		t.Error("SKILL.md does not tell the PR carries an Acceptance criteria section")
	}
}
