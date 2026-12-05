package app

import (
	"errors"
	"strings"
	"testing"
)

const migrationItem = "---\nname: Deploy order: schema first, workers after\ndescription: Workers must not start before the schema is migrated\nmetadata:\n  type: project\n---\n\n" +
	"When deploying lumen, apply the database migration first and only then restart the workers; a worker on the old schema fails on the first job with the new column. The migration command is lumenctl migrate.\n"

// F-0576 crit. 7: an item that says what an active note says is not proposed,
// even when the titles share no words (Gauntlet round 1).
func TestHarvestSimilarByContent(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	if _, err := CreateNote(repoDir, projDir, "Run schema migrations before restarting the workers", "corpo real da nota", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	mem := memFixture(t, map[string]string{"migration.md": migrationItem})
	cache := t.TempDir()
	it := memItems(t, repoDir, cache, mem)["migration.md"]
	if it.Verdict != "similar" || len(it.Similar) != 1 || it.Similar[0].ID != "N-0001" {
		t.Fatalf("item = %+v", it)
	}
	_, err := TakeHarvest(repoDir, projDir, cache, mem, "migration.md", HarvestTake{})
	if !errors.Is(err, ErrHarvestNotProposed) || !strings.Contains(err.Error(), "cerne note errata N-0001") {
		t.Fatalf("take: %v", err)
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "migration.md", HarvestTake{Force: true}); err != nil {
		t.Fatalf("forced take: %v", err)
	}
}

// F-0576 crit. 7: an item harvested into a note is not "similar" to that note.
func TestHarvestItemIsNotSimilarToItsOwnNote(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	n, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{})
	if err != nil {
		t.Fatal(err)
	}
	it := memItems(t, repoDir, cache, mem)["gitea.md"]
	if it.State != "harvested" || it.Note != n.ID || len(it.Similar) != 0 {
		t.Fatalf("item = %+v", it)
	}
}
