package lint

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0534 crit. 1
// A child with no numbered criteria has nothing left to prove: citing it covers
// the epic criterion. Intended, pinned here.
func TestCriterionTests_ChildWithoutCriteriaCoversVacuously(t *testing.T) {
	repo := ctEpicRepo(t, map[string]string{
		"E-9100": ctHead + "1. QUANDO a O SISTEMA DEVE b, provado por [[F-9101]].\n",
		"F-9101": "# no numbered criteria\n",
	})
	epic := ctFeat("E-9100", domain.StateInDevelopment)
	child := ctFeat("F-9101", domain.StateImplemented)
	child.Parent = "E-9100"
	ev := []domain.Event{ctStarted("E-9100", ctAfter)}
	if got := CriterionTestFindings(repo, []store.Feature{epic, child}, ev, ctIdx()); len(got) != 0 {
		t.Errorf("findings = %v, want none", ctRules(got))
	}
}
