package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0797 crit. 6: a card approved under advanced has no plan.md, and a push
// refuses a new one with no cerne_id. Back under standard, the refusal says how
// to create it.
func TestPlanRefusalSaysHowToCreateThePlan(t *testing.T) {
	f := store.Feature{ID: "F-0009", Title: "Keep the filter", State: domain.StateApproved}
	err := checkActionDocs(f, domain.ActionStart, domain.DocSet{HasSpec: true})
	if err == nil || !strings.Contains(err.Error(), "cerne_id: F-0009") {
		t.Errorf("the start refusal must say how to create plan.md: %v", err)
	}
	if got := EditDoc(f, "spec.md"); strings.Contains(got, "cerne_id") {
		t.Errorf("only plan.md may be missing: %s", got)
	}
}
