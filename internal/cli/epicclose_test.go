package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedEpicToClose makes F-0001 (in development) an epic: F-0002, implemented
// with its PR, is its child.
func seedEpicToClose(t *testing.T, repoDir string) {
	t.Helper()
	seedResultFeatures(t, repoDir, domain.StateInDevelopment, domain.StateImplemented)
	k, err := store.LoadFeature(repoDir, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	k.Parent, k.DeliveryMRURL = "F-0001", "https://example.com/o/r/pulls/2"
	if err := store.SaveFeature(repoDir, k); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}

// The complete of an epic asks no delivery PR, and the epic is not put in
// FINISH DELIVERY for lack of one.
// F-0598 crit. 7
func TestEpicCompleteAndNextAskNoPR(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEpicToClose(t, repoDir)

	out, err := execCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("complete the epic: %v\n%s", err, out)
	}
	block := strings.Join(nextStepBlock(t, out), "\n")
	if strings.Contains(block, "record the delivery PR") || !strings.Contains(block, "human accept: cerne feature accept F-0001") {
		t.Errorf("the epic's Next step block:\n%s", block)
	}
	out, err = execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if fin := nextBlock(out, "FINISH DELIVERY"); strings.Contains(fin, "F-0001") {
		t.Errorf("the epic is in FINISH DELIVERY:\n%s", out)
	}
	if acc := nextBlock(out, "WAITING FOR HUMAN ACCEPT"); !strings.Contains(acc, "F-0001") {
		t.Errorf("the epic must wait on the human accept:\n%s", out)
	}
}

// Under the merge gate the implemented epic waits on the human accept, while a
// feature with its PR waits on the merge.
// F-0598 crit. 8
func TestNextEpicUnderMergeGateWaitsOnHumanAccept(t *testing.T) {
	projDir, _ := mergeGateProject(t, &cliFakeForge{pr: cliMergedPR},
		store.Feature{ID: "E-0001", State: domain.StateImplemented},
		store.Feature{ID: "F-0002", Parent: "E-0001", State: domain.StateDone, DeliveryMRURL: "https://github.com/o/r/pull/2"},
		store.Feature{ID: "F-0003", State: domain.StateImplemented, DeliveryMRURL: "https://github.com/o/r/pull/3"})

	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	merge, accept := nextBlock(out, "WAITING FOR THE MERGE (1)"), nextBlock(out, "WAITING FOR HUMAN ACCEPT (1)")
	if !strings.Contains(merge, "F-0003") || strings.Contains(merge, "E-0001") {
		t.Errorf("WAITING FOR THE MERGE must hold F-0003 alone:\n%s", out)
	}
	if !strings.Contains(accept, "E-0001") || strings.Contains(accept, "F-0003") {
		t.Errorf("WAITING FOR HUMAN ACCEPT must hold E-0001 alone:\n%s", out)
	}
	if fin := nextBlock(out, "FINISH DELIVERY"); fin != "" {
		t.Errorf("nothing owes a delivery:\n%s", out)
	}

	out, err = execCerne(t, "next", "E-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "a human runs 'cerne feature accept E-0001'") {
		t.Fatalf("next E-0001: %v\n%s", err, out)
	}
}
