package skills

import (
	"os"
	"strings"
	"testing"
)

// F-0774 crit. 7: the authoring skill teaches to ask the base, with 2 to 4
// short questions, before the spec is written.
func TestSkillTeachesContextAboutBeforeTheSpec(t *testing.T) {
	b, err := os.ReadFile("../../skills/cerne-authoring/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	step := strings.Index(text, "cerne context --about \"<question>\"")
	if step < 0 || step > strings.Index(text, "1. **Create**") || !strings.Contains(text[:step+200], "2 to 4 short questions") {
		t.Fatal("the skill does not teach the step before the spec")
	}
}
