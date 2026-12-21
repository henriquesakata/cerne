package lint

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0693 crit. 1
func TestCriterionTests_EpicRefusalListsFinishedChildren(t *testing.T) {
	repo := ctEpicRepo(t, map[string]string{"E-9100": ctHead + "1. QUANDO a O SISTEMA DEVE b.\n"})
	epic := ctFeat("E-9100", domain.StateInDevelopment)
	all := []store.Feature{epic}
	for id, st := range map[string]domain.FeatureState{"F-9101": domain.StateImplemented, "F-9102": domain.StateDone, "F-9103": domain.StateInDevelopment} {
		k := ctFeat(id, st)
		k.Parent = "E-9100"
		all = append(all, k)
	}
	got := CriterionTestFindings(repo, all, []domain.Event{ctStarted("E-9100", ctAfter)}, ctIdx())
	if len(got) != 1 {
		t.Fatalf("findings = %v", got)
	}
	d := got[0].Detail
	for _, w := range []string{"cite the child that proves it", "[[F-9101]]", "[[F-9102]]"} {
		if !strings.Contains(d, w) {
			t.Errorf("detail lacks %q: %s", w, d)
		}
	}
	if strings.Contains(d, "F-9103]]") {
		t.Errorf("detail lists a child still in development: %s", d)
	}
}
