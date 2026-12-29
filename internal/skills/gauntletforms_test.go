package skills

import (
	"os"
	"regexp"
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

// No text counts the bar forms: the count went stale with the critic-only one.
// The template and the skill say what a critic-only card owes instead of the
// round.
// F-0772 crit. 7
func TestNoTextCountsTheBarForms(t *testing.T) {
	counts := regexp.MustCompile(`(?i)(three|four|five) (literal |accepted )?forms|(three|four|five) forms:|três formas|one of the two recorded exemptions;`)
	for _, p := range []string{
		"../app/chat.go", "../cli/transitioncmd.go", "../spectmpl/spectmpl.go",
		"../../ui/src/i18n.tsx", "../guide/faq.md", "../../docs/explanation/the-gauntlet.md",
		"../../skills/cerne-authoring/reference/gauntlet.md", "../../skills/cerne-authoring/reference/epics.md",
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if found := counts.FindString(string(b)); found != "" {
			t.Errorf("%s counts the bar forms: %q", p, found)
		}
	}
	for p, wants := range map[string][]string{
		"../restmpl/restmpl.go":                 {"except on a critic-only card", "menos num card só com o crítico"},
		"../../skills/cerne-authoring/SKILL.md": {"A critic-only card runs the critic, no judge.", "A critic-only card owes the recorded pass, not the round."},
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s does not say %q", p, want)
			}
		}
	}
}
