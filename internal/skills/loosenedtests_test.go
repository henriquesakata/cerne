package skills

import (
	"os"
	"strings"
	"testing"
)

// A signal of the bundle's block that the critic reports is a finding like the
// others: it owes a disposition.
// F-0833 crit. 13
func TestGauntletDisposesOfLoosenedTests(t *testing.T) {
	b, err := os.ReadFile("../../skills/cerne-authoring/reference/gauntlet.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`LOOSENED TESTS`", "TESTES AFROUXADOS", "a place to look, not a defect",
		"removed a test from a test file", "report only what weakened the proof with no reason in the criteria or in the declared deviations",
		"Each signal the critic reports gets a disposition like any other finding."} {
		if !strings.Contains(string(b), want) {
			t.Errorf("reference/gauntlet.md misses %q", want)
		}
	}
}
