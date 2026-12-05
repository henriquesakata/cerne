package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0576 crit. 5: when the record cannot be written after the note exists, the
// error is distinct and the note comes back with it.
func TestHarvestRecordFailureIsDistinctAndKeepsTheNote(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	if err := os.Mkdir(filepath.Join(cache, harvestFile), 0o755); err != nil { // a folder where the file goes
		t.Fatal(err)
	}
	mem := memFixture(t, harvestFiles)
	n, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{})
	if !errors.Is(err, ErrHarvestNotRemembered) || n.ID == "" {
		t.Fatalf("n = %q, err = %v", n.ID, err)
	}
	if _, lerr := store.LoadNote(repoDir, n.ID); lerr != nil {
		t.Fatalf("the note must exist: %v", lerr)
	}
}
