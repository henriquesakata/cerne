package app

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0731 crit. 10, 12
func TestDashboard_HasADreamingCardOnlyWithAnAcceptInThePeriod(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	for _, flow := range []string{"true", "false"} {
		got, err := Dashboard(repo, dashProject(t, "features.enabled", flow), dreamT0.AddDate(0, 6, 0), 7)
		if err != nil || got.Dream != nil {
			t.Fatalf("flow %s, no accept in the period: %+v, %v", flow, got.Dream, err)
		}
	}
	if err := store.AppendEvent(repo, dreamEv(dreamT0, "N-0001", "dream.accepted", map[string]string{"kind": "new"})); err != nil {
		t.Fatal(err)
	}
	for _, flow := range []string{"true", "false"} {
		got, err := Dashboard(repo, dashProject(t, "features.enabled", flow), dreamT0, 7)
		if err != nil || got.Dream == nil || got.Dream.New != 1 {
			t.Fatalf("flow %s: %+v, %v", flow, got.Dream, err)
		}
	}
}
