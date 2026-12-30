package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
)

// B-0162: in an unattended session (claude -p) no Next step asks for a wait
// left in the background, which would keep the process alive.
func TestGateTextsUnattended(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "0")
	const stop = "no person attends this session: leave no cerne feature wait running (its process would not end), just stop"
	check := func(out string) {
		t.Helper()
		if !strings.Contains(out, stop) || strings.Contains(out, "in the background") {
			t.Errorf("unattended output:\n%s", out)
		}
	}
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.approve", "human") // reads the human gate (F-0810)
	out, err := cardNew(t, "Exportar o kanban em CSV", "--context", "o time pede", "--dir", projDir)
	if err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	check(out)

	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Problema real descrito aqui."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "retag", "F-0001", "--facet", "code", "--component", "cli", "--dir", projDir); err != nil {
		t.Fatalf("retag: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	out, _ = execCerne(t, "feature", "approve", "F-0001", "--check", "--dir", projDir)
	check(out)

	seedResultFeatures(t, repoDir, domain.StateInDevelopment)
	out, err = execCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	check(out)
}

// B-0162: under the merge gate the complete keeps where the acceptance is
// recorded, without the wait.
func TestCompleteUnattendedUnderMergeGate(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ATTENDED", "0")
	projDir, _, repoDir := setupProject(t)
	setAcceptGate(t, projDir, project.GateMerge)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment)
	costSessions(t, repoDir)
	out, _, err := execCerneSplit(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	block := nextStepBlock(t, out)
	want := "  - to record the acceptance on the merge: no person attends this session: leave no cerne feature wait running (its process would not end), just stop; after the merge run 'cerne feature accept F-0001 --merged'"
	if len(block) != 3 || block[2] != want {
		t.Errorf("block = %q", block)
	}
}
