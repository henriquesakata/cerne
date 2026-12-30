package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// setPlanGate writes [gates] plan in the project's .cernerc, as the owner does.
func setPlanGate(t *testing.T, projDir, value string) {
	t.Helper()
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Gates.Plan = value
	if err := project.SaveConfig(projDir, cfg); err != nil {
		t.Fatal(err)
	}
}

// featureState is the stored state of card id.
func featureState(t *testing.T, repoDir, id string) domain.FeatureState {
	t.Helper()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	return f.State
}

// startedRecord is the plan entry of card id's last start event.
func startedRecord(t *testing.T, repoDir, id string) string {
	t.Helper()
	evs, err := store.ReadEventsOfType(repoDir, "feature.started")
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, ev := range evs {
		if ev.EntityID == id {
			got = ev.Payload["plan"]
		}
	}
	return got
}

// lintAccusesPlan reports whether lint charges card id a plan.
func lintAccusesPlan(t *testing.T, projDir, id string) bool {
	t.Helper()
	out, _ := execCerne(t, "lint", "--dir", projDir)
	return lineNames(out, id, "without a real plan.md")
}

const writtenPlan = "\n\n# Plano\n\n## Estratégia\n\nFazer.\n"

// F-0797 crit. 4, 6, 7
func TestPlanAdvancedStartsAStandardFeatureWithoutAPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setPlanGate(t, projDir, "advanced")
	bare, approved := approveCard(t, projDir, repoDir, "Bravo muda contrato", 1, "padrão")
	if hasDoc(repoDir, bare, "plan.md") {
		t.Error("approve created plan.md")
	}
	if !strings.Contains(approved, "Next step: 'cerne feature start "+bare+"'") {
		t.Errorf("approve:\n%s", approved)
	}
	out, err := execCerne(t, "next", bare, "--dir", projDir)
	if err != nil || !strings.Contains(out, "cerne feature start "+bare) || strings.Contains(out, "plan.md") {
		t.Errorf("next: %v\n%s", err, out)
	}
	stub, _ := approveCard(t, projDir, repoDir, "Charlie troca formato", 2, "padrão")
	writeDoc(t, repoDir, stub, "plan.md", "---\ncerne_id: "+stub+"\n---\n\n# Plano\n\n## Estratégia\n\n<!-- guia -->\n")
	commitBackend(t, repoDir)
	for _, id := range []string{bare, stub} {
		if out, err := execCerne(t, "feature", "start", id, "--dir", projDir); err != nil {
			t.Fatalf("start %s: %v\n%s", id, err, out)
		}
		if got := startedRecord(t, repoDir, id); got != "waived" {
			t.Errorf("start event of %s records plan = %q, want waived", id, got)
		}
		if lintAccusesPlan(t, projDir, id) {
			t.Errorf("lint charges %s a plan", id)
		}
	}
	// The key changed back after the start is no finding.
	setPlanGate(t, projDir, "standard")
	if lintAccusesPlan(t, projDir, bare) {
		t.Error("lint follows the key, not the start")
	}
}

// F-0797 crit. 6: approve --check says in one line that the card starts with no plan.
func TestPlanAdvancedApproveCheckSaysNoPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	const line = "gates.plan = advanced: this standard feature starts without a plan."
	for i, c := range lightLevels {
		id := newFeature(t, projDir, c.title, i+1)
		writeDocRaw(t, repoDir, id, "spec.md", lightSpec(id, c.level, namedBarLines))
		commitBackend(t, repoDir)
		for _, key := range []string{"standard", "advanced"} {
			setPlanGate(t, projDir, key)
			out, _ := execCerne(t, "feature", "approve", id, "--check", "--dir", projDir)
			want := key == "advanced" && c.level == "padrão"
			if got := strings.Count(out, line) == 1; got != want {
				t.Errorf("level %q, key %s: line = %v, want %v\n%s", c.level, key, got, want, out)
			}
		}
	}
}

// F-0797 crit. 5
func TestPlanAdvancedKeepsThePlanOfTheOthers(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setPlanGate(t, projDir, "advanced")
	seq := 0
	for _, c := range lightLevels {
		if c.level == "padrão" {
			continue
		}
		seq++
		id, _ := approveCard(t, projDir, repoDir, c.title, seq, c.level)
		out, err := execCerne(t, "feature", "start", id, "--dir", projDir)
		if c.light != (err == nil) || !c.light && !errors.Is(err, domain.ErrGatePlanRequired) {
			t.Errorf("start of level %q = %v\n%s", c.level, err, out)
		}
	}
}

// F-0797 crit. 5: a standard feature with children is an epic, also when the
// first child starts it by itself.
func TestPlanAdvancedKeepsTheEpicsPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setPlanGate(t, projDir, "advanced")
	parent := newFeature(t, projDir, "Echo épico guarda filhos", 1)
	child := newFeature(t, projDir, "Alfa ajusta rótulo", 2)
	if out, err := execCerne(t, "feature", "reparent", child, parent, "--dir", projDir); err != nil {
		t.Fatalf("reparent: %v\n%s", err, out)
	}
	writeDocRaw(t, repoDir, parent, "spec.md", lightSpec(parent, "padrão", namedBarLines))
	writeDocRaw(t, repoDir, child, "spec.md", lightSpec(child, "padrão", namedBarLines))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "approve", parent, "--force", "--dir", projDir); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	if !hasDoc(repoDir, parent, "plan.md") {
		t.Error("approve of a feature with children wrote no plan stub")
	}
	if out, err := execCerne(t, "feature", "start", child, "--dir", projDir); err != nil {
		t.Fatalf("start child: %v\n%s", err, out)
	}
	if got := featureState(t, repoDir, parent); got != domain.StateApproved {
		t.Errorf("parent = %s, want approved: it has no plan", got)
	}
	if _, err := execCerne(t, "feature", "start", parent, "--dir", projDir); !errors.Is(err, domain.ErrGatePlanRequired) {
		t.Errorf("start of the parent = %v, want the plan gate", err)
	}
}

// F-0797 crit. 7: a card that started with a plan and lost it stays accused,
// whatever the key says afterwards, also after a revert and a new start.
func TestLostPlanIsStillAccused(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id, _ := approveCard(t, projDir, repoDir, "Bravo muda contrato", 1, "padrão")
	writeDoc(t, repoDir, id, "plan.md", "---\ncerne_id: "+id+"\n---"+writtenPlan)
	commitBackend(t, repoDir)
	mustStart := func() {
		t.Helper()
		if out, err := execCerne(t, "feature", "start", id, "--dir", projDir); err != nil {
			t.Fatalf("start: %v\n%s", err, out)
		}
	}
	losePlan := func() {
		t.Helper()
		if err := os.Remove(filepath.Join(repoDir, "content", "features", id, "plan.md")); err != nil {
			t.Fatal(err)
		}
		commitBackend(t, repoDir)
		setPlanGate(t, projDir, "advanced")
		if !lintAccusesPlan(t, projDir, id) {
			t.Error("a lost plan is not accused")
		}
	}
	mustStart()
	losePlan()

	// Started without one, reverted and started again with one: the last start counts.
	writeDoc(t, repoDir, id, "plan.md", "---\ncerne_id: "+id+"\n---"+writtenPlan)
	commitBackend(t, repoDir)
	revert := func() {
		t.Helper()
		if out, err := execCerne(t, "feature", "revert", id, "--reason", "no", "--dir", projDir); err != nil {
			t.Fatalf("revert: %v\n%s", err, out)
		}
	}
	revert()
	if err := os.Remove(filepath.Join(repoDir, "content", "features", id, "plan.md")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	mustStart()
	if lintAccusesPlan(t, projDir, id) {
		t.Error("accused after a start without a plan")
	}
	revert()
	setPlanGate(t, projDir, "standard")
	writeDoc(t, repoDir, id, "plan.md", "---\ncerne_id: "+id+"\n---"+writtenPlan)
	commitBackend(t, repoDir)
	mustStart()
	if got := startedRecord(t, repoDir, id); got != "" {
		t.Errorf("a start with a plan records %q", got)
	}
	losePlan()
}

// F-0797 crit. 8, 9: a written plan is read as today, and the result keeps the
// standard sections.
func TestPlanAdvancedStillUsesAPlanAndTheLongResult(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setPlanGate(t, projDir, "advanced")
	id, _ := approveCard(t, projDir, repoDir, "Bravo muda contrato", 1, "padrão")
	writeDoc(t, repoDir, id, "plan.md", "---\ncerne_id: "+id+"\n---"+writtenPlan)
	commitBackend(t, repoDir)
	out, err := execCerne(t, "feature", "start", id, "--dir", projDir)
	if err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	// F-0803 crit. 12: no tick order, with or without a plan.
	if strings.Contains(out, "tick finished tasks") || startedRecord(t, repoDir, id) != "" {
		t.Errorf("a written plan is not used:\n%s", out)
	}
	res, err := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	if err != nil || !strings.Contains(string(res), "## Aprendizados e desvios") {
		t.Errorf("result stub lost its sections: %v\n%s", err, res)
	}
}
