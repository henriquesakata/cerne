package cli

import "testing"

// F-0534 crit. 3
func TestApproveEpicWithUncitedCriterionIsNotRefused(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := newFeature(t, projDir, "Epic", 1)
	child := newFeature(t, projDir, "Child", 2)
	writeDoc(t, repoDir, epic, "spec.md", realDoc(epic, "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "reparent", child, epic, "--dir", projDir); err != nil {
		t.Fatalf("reparent: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "approve", epic, "--dir", projDir); err != nil {
		t.Fatalf("approve refused over a criterion that cites no child: %v\n%s", err, out)
	}
}
