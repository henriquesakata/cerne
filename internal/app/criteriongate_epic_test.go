package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// epicGateFixture builds an epic E-9100 whose criterion cites the child F-9101,
// implemented, with the child's test body written to the project.
func epicGateFixture(t *testing.T, childTest string) (repoDir, projDir string, epic store.Feature) {
	t.Helper()
	repoDir, projDir = t.TempDir(), t.TempDir()
	head := "## Objetivo e critérios de aceitação\n\n"
	specs := map[string]string{
		"E-9100": head + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9101]].\n",
		"F-9101": head + "1. QUANDO c O SISTEMA DEVE d.\n",
	}
	for id, spec := range specs {
		dir := filepath.Join(repoDir, "content", "features", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(spec), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	epic = store.Feature{ID: "E-9100", Title: "Epic", State: domain.StateInDevelopment}
	child := store.Feature{ID: "F-9101", Title: "Child", Parent: "E-9100", State: domain.StateImplemented}
	for _, f := range []store.Feature{epic, child} {
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	ev := domain.NewEvent("E-9100", "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "a_test.go"), []byte(childTest), 0o644); err != nil {
		t.Fatal(err)
	}
	return repoDir, projDir, epic
}

// F-0534 crit. 1, 2
func TestCheckCriterionTests_EpicCompletesOnProvenChildren(t *testing.T) {
	repoDir, projDir, epic := epicGateFixture(t, "package x\n// F-9101 crit. 1\n")
	if err := CheckCriterionTests(repoDir, projDir, epic); err != nil {
		t.Errorf("epic proven by its child refused: %v", err)
	}
	repoDir, projDir, epic = epicGateFixture(t, "package x\n// unrelated\n")
	err := CheckCriterionTests(repoDir, projDir, epic)
	if !errors.Is(err, ErrCriterionTestMissing) {
		t.Fatalf("err = %v, want ErrCriterionTestMissing for the child with no mark", err)
	}
}
