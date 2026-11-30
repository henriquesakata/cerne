package cli

import (
	"strings"
	"testing"
)

// F-0534 crit. 3, 4
func TestApproveCheckWarnsEpicCriteriaWithoutChild(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	projDir, _, repoDir := setupProject(t)
	epic := newFeature(t, projDir, "Epic", 1)
	child := newFeature(t, projDir, "Child", 2)
	spec := "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b, provado por [[" + child + "]].\n2. QUANDO c O SISTEMA DEVE d."
	writeDoc(t, repoDir, epic, "spec.md", realDoc(epic, spec))
	writeDoc(t, repoDir, child, "spec.md", realDoc(child, spec))
	commitBackend(t, repoDir)
	t.Setenv("CERNE_ACTOR", "agent")

	// no child yet: the first card is a plain feature, no warning
	out, err := execCerne(t, "feature", "approve", child, "--check", "--dir", projDir)
	if strings.Contains(out, "complete will ask") {
		t.Fatalf("plain feature warned (err %v):\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "reparent", child, epic, "--dir", projDir); err != nil {
		t.Fatalf("reparent: %v\n%s", err, out)
	}
	out, _ = execCerne(t, "feature", "approve", epic, "--check", "--dir", projDir)
	for _, want := range []string{
		"Warnings (they do not block the approve):",
		"criterion 2 cites no child and is not marked (manual verification): complete will ask for a test marked " + epic + " crit. 2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("check output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "criterion 1 cites no child") {
		t.Errorf("criterion 1 cites a child but was warned:\n%s", out)
	}
}
