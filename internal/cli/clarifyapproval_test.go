package cli

import (
	"strings"
	"testing"
)

// TestClarifyAnswerSaysWhetherApprovalHeld (F-0556 crit. 7): answering or
// correcting a question of an approved spec ends with one line on the
// approval — still valid after a listed option, stale (the push's wording)
// after free text. A candidate's answer prints no such line.
func TestClarifyAnswerSaysWhetherApprovalHeld(t *testing.T) { // F-0556 crit. 7
	projDir, _, _ := setupProject(t)
	newFeatureWithSpec(t, projDir, "Com perguntas", clarifySpecBody())

	out, err := execCerne(t, "clarify", "answer", "F-0001", "2", "--answer", "json", "--dir", projDir)
	if err != nil || strings.Contains(out, "approval") {
		t.Fatalf("candidate answer (%v) speaks of an approval:\n%s", err, out)
	}

	if out, err := execCerne(t, "feature", "approve", "F-0001", "--force", "--dir", projDir); err != nil {
		t.Fatalf("approve --force: %v\n%s", err, out)
	}
	const kept = "F-0001: approval still valid — the spec still matches what was approved"
	const stale = "F-0001: approval is now stale — spec changed since approval; it is approved again with 'cerne feature approve F-0001' (start is blocked until then)"
	steps := []struct {
		args []string
		want string
	}{
		{[]string{"clarify", "answer", "F-0001", "1", "--pick", "1"}, kept},
		{[]string{"clarify", "correct", "F-0001", "1", "--answer", "assincrona"}, kept},
		{[]string{"clarify", "correct", "F-0001", "1", "--answer", "assincrona, com fila"}, stale},
	}
	for _, s := range steps {
		out, err := execCerne(t, append(s.args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", s.args, err, out)
		}
		if !strings.Contains(out, s.want+"\n") {
			t.Fatalf("%v: want the line %q:\n%s", s.args, s.want, out)
		}
	}
}
