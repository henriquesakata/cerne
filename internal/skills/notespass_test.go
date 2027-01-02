package skills

import (
	"os"
	"strings"
	"testing"
)

// The notes reference says the pass is the way when many notes have no
// condition, and that a person accepts what it proposes.
// F-0783 crit. 6
// F-0820 crit. 11
func TestNotesReferencePointsToThePass(t *testing.T) {
	b, err := os.ReadFile("../../skills/cerne-authoring/reference/notes-and-knowledge.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"With 10 or more active notes without a condition, linked or not, the line points instead to the short pass `cerne dream --notes --due`",
		"The short pass is the way for notes with no condition: run it again until none is left",
		"**a person** accepts by group",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the notes reference does not say %q", want)
		}
	}
}
