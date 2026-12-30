package skills

import (
	"os"
	"strings"
	"testing"
)

// F-0804 crit. 11: the epics reference carries the card-type table and teaches
// the T- child as the common path; SKILL.md points at it.
func TestSkillTeachesWhichCard(t *testing.T) {
	read := func(p string) string {
		b, err := os.ReadFile("../../skills/cerne-authoring/" + p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	epics := read("reference/epics.md")
	for _, want := range []string{"| Task (`T-`) |", "| Work (`W-`) |", "it is a feature, not a bug", "There is no loose task",
		"common path", "exception"} {
		if !strings.Contains(epics, want) {
			t.Errorf("epics.md lacks %q", want)
		}
	}
	if task, child := strings.Index(epics, "cerne task new"), strings.Index(epics, "--parent F-NNNN`, one complete card"); task < 0 || (child >= 0 && child < task) {
		t.Errorf("epics.md teaches the F- child before the T- one")
	}
	if !strings.Contains(read("SKILL.md"), "which card: `reference/epics.md`") {
		t.Errorf("SKILL.md does not point at the table")
	}
}
