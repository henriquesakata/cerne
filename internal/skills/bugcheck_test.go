package skills

import (
	"os"
	"strings"
	"testing"
)

// F-0789 crit. 10: every agent text about the gates names the bug exception.
func TestSkillNamesTheBugException(t *testing.T) {
	skill, err := os.ReadFile("../../skills/cerne-authoring/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	refs := references(t)
	for name, text := range map[string]string{"SKILL.md": string(skill), "lifecycle.md": refs["lifecycle.md"], "epics.md": refs["epics.md"]} {
		for _, want := range []string{"gates.bug_check", "cerne bug verify"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
	for _, gone := range []string{"ask a human to run `cerne feature approve B-NNNN` and stop — you do not approve your own demand.", "a bug stays `candidate` until a human approves"} {
		if strings.Contains(refs["epics.md"], gone) {
			t.Errorf("epics.md still says %q", gone)
		}
	}
}

// F-0802 crit. 9: the rule of an agent's own bug tells the whole flow.
func TestSkillTellsTheSecondVote(t *testing.T) {
	epics := references(t)["epics.md"]
	for _, want := range []string{"second vote", "cerne feature reject", "--handled-by", "a person"} {
		if !strings.Contains(epics, want) {
			t.Errorf("epics.md lacks %q", want)
		}
	}
}
