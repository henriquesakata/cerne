package cli

import (
	"strings"
	"testing"
)

// F-0789 crit. 9: cerne show says the check approved; a revert to candidate and
// a person's re-approval clear it.
func TestShowApprovedByCheck(t *testing.T) {
	projDir, repoDir := routeProject(t)
	id := agentBug(t, projDir, "Save crashes")
	mustVerify(t, projDir, id, "confirmed", fromSpec...)
	file := loadCard(t, repoDir, id).ApprovedCheck
	const line = "approved: by an independent check ("
	wantAll(t, "show", runOK(t, "show", id, "--dir", projDir), line+file+")")

	body := strings.Replace(bugSpec(t, repoDir, id), "breaks at save", "breaks at save, twice", 1)
	runOK(t, "feature", "spec", id, "--file", writeBodyFile(t, body), "--dir", projDir)
	t.Setenv("CERNE_ACTOR", "human")
	runOK(t, "feature", "approve", id, "--dir", projDir)
	wantNone(t, "show after a person's re-approval", runOK(t, "show", id, "--dir", projDir), line)

	t.Setenv("CERNE_ACTOR", "agent")
	other := agentBug(t, projDir, "Load hangs", "--force")
	mustVerify(t, projDir, other, "confirmed", fromSpec...)
	runOK(t, "feature", "revert", other, "--reason", "no", "--dir", projDir)
	wantNone(t, "show after the revert", runOK(t, "show", other, "--dir", projDir), line)
}
