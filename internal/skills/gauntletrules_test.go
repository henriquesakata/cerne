package skills

import (
	"os"
	"strings"
	"testing"
)

// The protocol has the critic check the diff against the rules of the bundle
// and give a broken one a disposition like any other finding.
// F-0780 crit. 7
func TestGauntletChecksTheDiffAgainstTheProjectRules(t *testing.T) {
	b, err := os.ReadFile("../../skills/cerne-authoring/reference/gauntlet.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`PROJECT RULES`", "REGRAS DO PROJETO", "check the diff against each rule", "cites the note's id", "gets a disposition like any other"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("reference/gauntlet.md misses %q", want)
		}
	}
}
