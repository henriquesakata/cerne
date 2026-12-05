package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// F-0576 crit. 3, 6: only regular files are items — a symlink (even to a valid
// .md outside the folder) and a folder named *.md are not listed or takeable.
func TestHarvestSkipsNonRegularEntries(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("---\ntype: project\n---\nfrom outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(mem, "link.md")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if err := os.Mkdir(filepath.Join(mem, "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	got := memItems(t, repoDir, cache, mem)
	if _, ok := got["link.md"]; ok {
		t.Error("symlink listed")
	}
	if _, ok := got["dir.md"]; ok {
		t.Error("folder listed")
	}
	if _, ok := got["gitea.md"]; !ok {
		t.Error("regular file missing")
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "link.md", HarvestTake{Force: true}); !errors.Is(err, ErrHarvestNotItem) {
		t.Errorf("take symlink: %v", err)
	}
}
