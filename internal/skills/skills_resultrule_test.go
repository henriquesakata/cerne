package skills

import (
	"os"
	"strings"
	"testing"
)

// F-0795 crit. 11
func TestCerneAuthoringTeachesWhatTheResultKeeps(t *testing.T) {
	c := fullAuthoring(t)
	for _, want := range []string{
		"with only what the code does not tell",
		"each criterion with no marked test, or with a reservation",
		"do not list files, functions or modules",
		"decisions the spec did not make",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("skill missing %q", want)
		}
	}
	for _, gone := range []string{"**What changed**", "Acceptance · What changed", "Aceitação · O que mudou"} {
		if strings.Contains(c, gone) {
			t.Errorf("skill still teaches %q", gone)
		}
	}
}

// F-0795 crit. 11
func TestTheDevProfileTeachesWhatTheResultKeeps(t *testing.T) {
	b, err := os.ReadFile("../../.claude/agents/dev.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"only what the code does not tell", "no marked test", "no list of files or functions"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("dev profile missing %q", want)
		}
	}
	if strings.Contains(string(b), "`O que mudou`") {
		t.Error("dev profile still asks for the What changed section")
	}
}

// F-0795 crit. 11: the Gauntlet reference and the template say it too.
func TestNoReferenceAsksALineOfEveryCriterion(t *testing.T) {
	c := fullAuthoring(t)
	for _, stale := range []string{
		"the result still cites `criterion N`, pt-BR `critério N`)",
		"a numbered criterion never cited",
		"**Acceptance** (pt-BR: Aceitação) — each numbered spec criterion →",
	} {
		if strings.Contains(c, stale) {
			t.Errorf("skill still says %q", stale)
		}
	}
}
