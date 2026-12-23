package app

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0721 crit. 6: a panic while the record is built is one line, and the card
// concludes.
func TestCompleteSurvivesAPanicBuildingTheRecord(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md", "result.md")
	old := buildRecord
	t.Cleanup(func() { buildRecord = old })
	buildRecord = func(string, string, string, string) (*CardUsage, error) { panic("boom") }
	out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	if err != nil || out.To != domain.StateImplemented {
		t.Fatalf("complete = %s, %v", out.To, err)
	}
	if !slices.Contains(out.Warnings, "usage record not written: panic: boom") {
		t.Fatalf("warnings = %q", out.Warnings)
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil || slices.ContainsFunc(events, func(e domain.Event) bool { return e.Type == domain.EventCardUsage }) {
		t.Fatalf("a record was written: %v", err)
	}
}
