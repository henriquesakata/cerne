package cli

import (
	"testing"
)

// untaggedAgentBug is an agent's bug with one impediment: no tags.
func untaggedAgentBug(t *testing.T, projDir, title string) string {
	t.Helper()
	out, err := execCerne(t, "bug", "new", title, "--context", "breaks at save", "--steps", "1. save",
		"--expected", "saves × crashes", "--level", "standard", "--origin", "agent", "--dir", projDir)
	if err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	return bindEffectIDRe.FindString(out)
}

// B-0198: a step that names an impediment also says the independent check
// comes after it, with its command.
func TestImpedimentStepNamesTheCheckAfter(t *testing.T) {
	projDir, _, _ := checkProject(t)
	id := untaggedAgentBug(t, projDir, "Save crashes")
	for name, args := range map[string][]string{
		"next":            {"next", id},
		"approve --check": {"feature", "approve", id, "--check"},
		"next queue":      {"next"},
	} {
		out, _ := execCerne(t, append(args, "--dir", projDir)...)
		wantAll(t, name, out, "untagged", "after that an independent check decides it", "cerne bug verify "+id+" --verdict")
	}
}

// B-0198: with the key off a person approves, so no check is announced.
func TestImpedimentStepKeyOffNamesNoCheck(t *testing.T) {
	projDir, _, _ := checkProject(t)
	id := untaggedAgentBug(t, projDir, "Save crashes")
	setSetting(t, projDir, "gates.bug_check", "off")
	out, _ := execCerne(t, "next", id, "--dir", projDir)
	wantNone(t, "next", out, "independent check", "bug verify")
}
