package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestRevertOnlySendBackNeedsAPushedResult: a Ready card an agent reverts, with
// no spec change, cannot complete again until its result is rewritten and
// pushed through the real path (pull, edit .docs/, push); an unchanged result
// leaves the complete refused with the way out in the message.
// F-0612 crit. 5
func TestRevertOnlySendBackNeedsAPushedResult(t *testing.T) {
	projDir, _, repoDir, id, resultPath := implementedResultProject(t)
	t.Setenv("CERNE_ACTOR", "agent")

	if out, err := execCerne(t, "feature", "revert", id, "--reason", "o botão sumiu", "--dir", projDir); err != nil {
		t.Fatalf("revert: %v\n%s", err, out)
	}
	if f, _ := store.LoadFeature(repoDir, id); f.State != domain.StateInDevelopment {
		t.Fatalf("state = %s, want in_development", f.State)
	}
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}

	// Nothing rewritten: a push of the unchanged result sends nothing, and the complete refuses.
	if out, err := execCerne(t, "push", "--dir", projDir); err != nil {
		t.Fatalf("push unchanged: %v\n%s", err, out)
	}
	_, err := execCerne(t, "feature", "complete", id, "--dir", projDir)
	if !errors.Is(err, app.ErrSentBackResultUnchanged) || !strings.Contains(err.Error(), "cerne feature complete "+id+" --file .docs/current/features/") || !strings.Contains(err.Error(), "o botão sumiu") {
		t.Fatalf("complete with the result unchanged = %v, want ErrSentBackResultUnchanged with the way out", err)
	}

	if err := os.WriteFile(resultPath, []byte(implementedResultBody(id, "critério 2 provado; botão corrigido.")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "push", "--dir", projDir); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "complete", id, "--dir", projDir); err != nil {
		t.Fatalf("complete after the pushed result: %v\n%s", err, out)
	}
	if f, _ := store.LoadFeature(repoDir, id); f.State != domain.StateImplemented {
		t.Fatalf("state = %s, want implemented again", f.State)
	}
}
