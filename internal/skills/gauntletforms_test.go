package skills

import (
	"os"
	"strings"
	"testing"
)

// The rule that says which bar form a delivery takes reads the same wherever
// it is said.
// F-0772 crit. 7
func TestEveryTextSaysWhenEachBarFormApplies(t *testing.T) {
	rules := []string{
		"Tests only: a single, local effect, or a fix with a regression test.",
		"Critic only: a change of behaviour, contract or format with nothing of the same class to put side by side.",
		"Critic and judge: a screen, a text, a prompt or an output someone reads, when there is a reference of the same class to compare.",
	}
	for _, p := range []string{
		"../../skills/cerne-authoring/SKILL.md",
		"../../skills/cerne-authoring/reference/gauntlet.md",
		"../guide/faq.md",
		"../../docs/explanation/the-gauntlet.md",
		"../../docs/reference/gated-transitions.md",
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rules {
			if !strings.Contains(string(b), r) {
				t.Errorf("%s does not say %q", p, r)
			}
		}
	}
	for _, p := range []string{"language.md", "epics.md"} {
		b, err := os.ReadFile("../../skills/cerne-authoring/reference/" + p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "Bar: critic only (") || !strings.Contains(string(b), "Barra: só o crítico (") {
			t.Errorf("%s lacks the critic-only form", p)
		}
	}
}
