package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// featureStepWords are the texts only the feature first steps carry.
var featureStepWords = []string{"Approve the spec", "Accept the delivery", "register the feature"}

func markKnowledge(t *testing.T, projDir string) {
	t.Helper()
	if err := project.SetSetting(projDir, "project.knowledge", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
}

func seedEvent(t *testing.T, repoDir, id, typ string) {
	t.Helper()
	if err := store.AppendEvent(repoDir, domain.NewEvent(id, typ, nil, "agent")); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
		t.Fatal(err)
	}
}

// TestNextKnowledgeFirstSteps: a knowledge project shows the note and
// reference steps, ticked by their events, plus the fixed ask line, and never
// the feature steps; with both done the block is gone.
// E-0007 crit. 1
// F-0529 crit. 2
func TestNextKnowledgeFirstSteps(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	markKnowledge(t, projDir)
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	for _, want := range []string{"FIRST STEPS", "[ ] Ask your agent:", "[ ] Register an external source: cerne reference new", `cerne ask "<question>"`} {
		if !strings.Contains(out, want) {
			t.Errorf("fresh knowledge project missing %q:\n%s", want, out)
		}
	}
	seedEvent(t, repoDir, "N-0001", "note.created")
	out, _ = execCerne(t, "next", "--dir", projDir)
	if !strings.Contains(out, "[x] Ask your agent:") || !strings.Contains(out, "[ ] Register an external source") || !strings.Contains(out, "cerne ask") {
		t.Errorf("after a note:\n%s", out)
	}
	for _, bad := range featureStepWords {
		if strings.Contains(out, bad) {
			t.Errorf("knowledge block shows feature text %q:\n%s", bad, out)
		}
	}
	seedEvent(t, repoDir, "R-0001", "reference.created")
	out, _ = execCerne(t, "next", "--dir", projDir)
	if strings.Contains(out, "FIRST STEPS") || !strings.Contains(out, "Nothing pending") {
		t.Errorf("both done: block must be gone:\n%s", out)
	}
}

// TestNextKnowledgeWithFeature: a knowledge project that gains a feature keeps
// the feature out of the first steps but lists it in its section.
// F-0529 crit. 6
func TestNextKnowledgeWithFeature(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.approve", "human") // reads the human gate (F-0810)
	markKnowledge(t, projDir)
	now := time.Now().UTC()
	f := store.Feature{ID: "F-0001", Title: "Candidata", State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, repoDir, "F-0001", "feature.created")
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	i, j := strings.Index(out, "FIRST STEPS"), strings.Index(out, "CANDIDATES (1)")
	if i < 0 || j < i {
		t.Fatalf("knowledge block must precede the candidate section:\n%s", out)
	}
	for _, bad := range featureStepWords {
		if strings.Contains(out, bad) {
			t.Errorf("feature step text %q in a knowledge block:\n%s", bad, out)
		}
	}
}

// TestNextCodeProjectIgnoresNotes: a project without the mark keeps the feature
// steps even when notes and references exist.
// F-0529 crit. 4
func TestNextCodeProjectIgnoresNotes(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedEvent(t, repoDir, "N-0001", "note.created")
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	// B-0196: by default a critic may have approved it already
	if !strings.Contains(out, "[ ] Approve the spec, if a critic agent has not approved it yet: ") || strings.Contains(out, "Register an external source") {
		t.Fatalf("code project must show the feature steps:\n%s", out)
	}
}

// F-0589 crit. 7: with the feature flow off, next shows the knowledge steps
// even though project.knowledge is off.
func TestNextFeatureFlowOffShowsKnowledgeSteps(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if !strings.Contains(out, "[ ] Register an external source: cerne reference new") {
		t.Errorf("flow off: missing the knowledge steps:\n%s", out)
	}
	for _, bad := range featureStepWords {
		if strings.Contains(out, bad) {
			t.Errorf("flow off: feature text %q:\n%s", bad, out)
		}
	}
}
