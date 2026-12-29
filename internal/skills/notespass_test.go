package skills

import (
	"os"
	"strings"
	"testing"
)

// The notes reference says the pass is the way when many notes have no
// condition, and that a person accepts what it proposes.
// F-0783 crit. 6
func TestNotesReferencePointsToThePass(t *testing.T) {
	b, err := os.ReadFile("../../skills/cerne-authoring/reference/notes-and-knowledge.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"With 10 or more active notes without a condition, linked or not, the line points instead to the pass `cerne dream --notes`",
		"In a base with many notes without a condition this pass is the way (F-0783): it proposes a condition for each and changes nothing by itself",
		"**a person** accepts by group",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the notes reference does not say %q", want)
		}
	}
}
