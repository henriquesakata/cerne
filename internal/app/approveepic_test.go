package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0534 crit. 3, 4
func TestApproveWarnings_EpicCriteriaWithoutChild(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repoDir, projDir, _ := newFeatureBackend(t)
	body := "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b, provado por [[F-0002]].\n2. QUANDO c O SISTEMA DEVE d.\n3. QUANDO e O SISTEMA DEVE f (verificação manual).\n"
	seedCandidateSpec(t, repoDir, "E-0001", body)
	seedCandidateSpec(t, repoDir, "F-0003", body) // a plain feature with the same spec

	got, err := ApproveWarnings(repoDir, projDir, "E-0001")
	if err != nil {
		t.Fatal(err)
	}
	want := "criterion 2 cites no child and is not marked (manual verification): complete will ask for a test marked E-0001 crit. 2"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("epic warnings = %q, want [%q]", got, want)
	}

	// an epic by its children, whatever its id
	child := store.Feature{ID: "F-0004", Title: "Child", Parent: "F-0003", State: domain.StateCandidate}
	if err := store.SaveFeature(repoDir, child); err != nil {
		t.Fatal(err)
	}
	got, _ = ApproveWarnings(repoDir, projDir, "F-0003")
	if len(got) != 1 || !strings.Contains(got[0], "F-0003 crit. 2") {
		t.Fatalf("epic by children warnings = %q", got)
	}

	// never an impediment
	imps, err := approveReadiness(repoDir, "E-0001", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, im := range imps {
		if strings.Contains(im.Message, "complete will ask") {
			t.Errorf("the warning leaked into the impediments: %+v", im)
		}
	}
}

// F-0534 crit. 4
func TestApproveWarnings_PlainFeatureGetsNoEpicWarning(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "F-0003", "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b.\n")
	got, err := ApproveWarnings(repoDir, projDir, "F-0003")
	if err != nil || len(got) != 0 {
		t.Fatalf("plain feature warnings = %q, err = %v; want none", got, err)
	}
}

// F-0693 crit. 3
func TestApproveWarnings_EpicCriterionListsFinishedChildren(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "E-0001", "## Objetivo e critérios de aceitação\n\n1. QUANDO a O SISTEMA DEVE b.\n")
	for id, st := range map[string]domain.FeatureState{"F-0011": domain.StateDone, "F-0012": domain.StateInDevelopment} {
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Kid", Parent: "E-0001", State: st}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ApproveWarnings(repoDir, projDir, "E-0001")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "cite the child that proves it") || !strings.Contains(got[0], "[[F-0011]]") || strings.Contains(got[0], "F-0012") {
		t.Fatalf("warnings = %q", got)
	}
}
