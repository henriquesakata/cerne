package skills

import (
	"os"
	"strings"
	"testing"
)

// The epics reference teaches the closing of an epic: the coverage command,
// the epic's result draft and that the epic owes no PR of its own.
// F-0598 crit. 10
func TestEpicsReferenceTeachesTheClosing(t *testing.T) {
	b, err := os.ReadFile("../../skills/cerne-authoring/reference/epics.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{
		"`cerne epic coverage E-NNNN`",
		"`cerne result draft E-NNNN`",
		"one line per criterion",
		"An epic owes no delivery PR",
		"WAITING FOR HUMAN ACCEPT",
		"`cerne feature learnings --skip E-NNNN",
	} {
		if !strings.Contains(string(b), sub) {
			t.Errorf("reference/epics.md missing %q", sub)
		}
	}
}
