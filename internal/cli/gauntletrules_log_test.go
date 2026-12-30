package cli

import (
	"strings"
	"testing"
)

// F-0780 crit. 8
func TestArtifactLogsTheNotesItSentToTheCritic(t *testing.T) {
	r := newRulesRig(t)
	r.note("Code rule", "x", "--when", "edit:code.go")
	r.note("Other rule", "x", "--when", "edit:other.go")
	r.block()
	r.block()

	out := r.run("note", "show", "N-0001")
	if !strings.Contains(out, "deliveries: 0\n") || !strings.Contains(out, "sent to the critic: 2 time(s)\n") {
		t.Errorf("show:\n%s", out)
	}
	if out := r.run("note", "show", "N-0001", "--json"); !strings.Contains(out, `"critic_deliveries": 2`) {
		t.Errorf("show --json:\n%s", out)
	}
	if out := r.run("note", "show", "N-0002"); strings.Contains(out, "critic") {
		t.Errorf("a note not in the block:\n%s", out)
	}
}
