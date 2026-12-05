package app

import (
	"errors"
	"testing"
)

// F-0576 crit. 3: a left item is a recorded human choice; taking it needs --force.
func TestHarvestTakingALeftItemNeedsForce(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	if err := LeaveHarvest(repoDir, cache, mem, "gitea.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{}); !errors.Is(err, ErrHarvestNotProposed) {
		t.Fatalf("take of a left item: %v", err)
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{Force: true}); err != nil {
		t.Fatalf("forced take of a left item: %v", err)
	}
}
