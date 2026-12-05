package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0576 crit. 3, 4: --force overrides only the verdict, never the duplicate guard.
func TestHarvestForceNeverBypassesTheDuplicateGuard(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	if _, err := CreateNote(repoDir, projDir, "Gitea token scope", "corpo real da nota", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	mem := memFixture(t, harvestFiles)
	if _, err := TakeHarvest(repoDir, projDir, t.TempDir(), mem, "gitea.md", HarvestTake{Force: true}); !errors.Is(err, ErrSimilarExists) {
		t.Fatalf("err = %v", err)
	}
}

// F-0576 crit. 4, 5: a harvested or changed item is never re-taken, forced or
// not, and cannot be left (that would erase the record); the refusal points at
// the erratum of the existing note.
func TestHarvestDoneItemsAreNeverRetaken(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	n, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(stage string) {
		t.Helper()
		_, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{Force: true})
		if !errors.Is(err, ErrHarvestDone) || !strings.Contains(err.Error(), "cerne note errata "+n.ID) {
			t.Errorf("%s take: %v", stage, err)
		}
		if err := LeaveHarvest(repoDir, cache, mem, "gitea.md"); !errors.Is(err, ErrHarvestDone) {
			t.Errorf("%s leave: %v", stage, err)
		}
	}
	check("harvested")
	if err := os.WriteFile(filepath.Join(mem, "gitea.md"), []byte("---\ntype: project\n---\nchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check("changed")
}

// F-0576 crit. 4: forcing a personal item is the human's decision.
func TestHarvestPersonalRefusalSaysWhoDecides(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	mem := memFixture(t, harvestFiles)
	_, err := TakeHarvest(repoDir, projDir, t.TempDir(), mem, "me.md", HarvestTake{})
	if err == nil || !strings.Contains(err.Error(), "the human's decision, not the agent's") {
		t.Fatalf("err = %v", err)
	}
}

// F-0576 crit. 5: the record is per memory folder, so --from A and --from B never share state.
func TestHarvestRecordIsPerMemoryFolder(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	a, b := memFixture(t, harvestFiles), memFixture(t, harvestFiles)
	if _, err := TakeHarvest(repoDir, projDir, cache, a, "gitea.md", HarvestTake{}); err != nil {
		t.Fatal(err)
	}
	if err := LeaveHarvest(repoDir, cache, a, "me.md"); err != nil {
		t.Fatal(err)
	}
	got := memItems(t, repoDir, cache, b)
	if got["gitea.md"].State != "" || got["me.md"].State != "" {
		t.Fatalf("B inherited A's record: %+v / %+v", got["gitea.md"], got["me.md"])
	}
	if memItems(t, repoDir, cache, a)["gitea.md"].State != "harvested" {
		t.Fatal("A lost its record")
	}
}
