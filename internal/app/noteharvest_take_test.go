package app

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

func memSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		st, _ := e.Info()
		out[e.Name()] = string(sha256.New().Sum(raw)) + st.ModTime().String() + string(rune(st.Size()))
	}
	return out
}

var harvestFiles = map[string]string{
	"MEMORY.md": memIndex,
	"gitea.md":  "---\ntype: project\n---\nThe PR token needs repository scope.\n",
	"me.md":     "---\ntype: user\n---\nI like terse answers.\n",
	"home.md":   "---\ntype: project\n---\nsee /Users/zed/x\n",
}

// F-0576 crit. 3, 5
func TestHarvestTakeCreatesTheNoteAndIsRemembered(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)

	n, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{Facets: []string{"infra"}, Components: []string{"gitea"}, Gist: "scope it", When: []string{"bash:git push"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadNote(repoDir, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "active" || got.Title != "Gitea token scope" || got.Gist != "scope it" || len(got.Facets) != 1 || len(got.When) != 1 {
		t.Fatalf("note = %+v", got)
	}
	if b, _ := store.LoadNoteContent(repoDir, n.ID); !strings.Contains(b, "\nThe PR token needs repository scope.\n") || strings.Contains(b, "type: project") {
		t.Fatalf("body = %q", b)
	}
	it := memItems(t, repoDir, cache, mem)["gitea.md"]
	if it.State != "harvested" || it.Note != n.ID {
		t.Fatalf("after take: %+v", it)
	}
	// changed after the harvest: back, with the note id
	if err := os.WriteFile(filepath.Join(mem, "gitea.md"), []byte("---\ntype: project\n---\nnew text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if it = memItems(t, repoDir, cache, mem)["gitea.md"]; it.State != "changed" || it.Note != n.ID {
		t.Fatalf("after edit: %+v", it)
	}
}

// F-0576 crit. 5
func TestHarvestLeaveIsRemembered(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	if err := LeaveHarvest(repoDir, cache, mem, "gitea.md"); err != nil {
		t.Fatal(err)
	}
	if it := memItems(t, repoDir, cache, mem)["gitea.md"]; it.State != "left" {
		t.Fatalf("after leave: %+v", it)
	}
	if err := os.WriteFile(filepath.Join(mem, "gitea.md"), []byte("---\ntype: project\n---\nnew\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if it := memItems(t, repoDir, cache, mem)["gitea.md"]; it.State != "" || it.Verdict != "propose" {
		t.Fatalf("a left item that changed must come back proposed: %+v", it)
	}
}

// F-0576 crit. 4
func TestHarvestTakeRefusesWhatIsNotProposedUnlessForced(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	for _, f := range []string{"me.md", "home.md"} {
		if _, err := TakeHarvest(repoDir, projDir, cache, mem, f, HarvestTake{}); !errors.Is(err, ErrHarvestNotProposed) {
			t.Fatalf("%s: err = %v", f, err)
		}
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("a refusal created %d notes", len(notes))
	}
	n, err := TakeHarvest(repoDir, projDir, cache, mem, "me.md", HarvestTake{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if it := memItems(t, repoDir, cache, mem)["me.md"]; it.State != "harvested" || it.Note != n.ID {
		t.Fatalf("forced item: %+v", it)
	}
}

// F-0576 crit. 3
func TestHarvestTakeUsesTheDuplicateGuard(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	if _, err := CreateNote(repoDir, projDir, "Gitea token scope", "corpo real da nota", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{}); !errors.Is(err, ErrHarvestNotProposed) {
		t.Fatalf("err = %v", err)
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{Force: true}); !errors.Is(err, ErrSimilarExists) {
		t.Fatalf("forced err = %v", err)
	}
	if it := memItems(t, repoDir, cache, mem)["gitea.md"]; it.State != "" {
		t.Fatalf("a refused take must not be remembered: %+v", it)
	}
}

// F-0576 crit. 3, 6
func TestHarvestOnlyListedItemsAndNeverWritesTheMemory(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, harvestFiles)
	before := memSnapshot(t, mem)

	for _, f := range []string{"../x.md", "sub/gitea.md", "..", "", "gone.md", "MEMORY.md", "notes.txt", filepath.Join(mem, "gitea.md")} {
		if _, err := TakeHarvest(repoDir, projDir, cache, mem, f, HarvestTake{Force: true}); !errors.Is(err, ErrHarvestNotItem) {
			t.Errorf("take %q: err = %v", f, err)
		}
		if err := LeaveHarvest(repoDir, cache, mem, f); !errors.Is(err, ErrHarvestNotItem) {
			t.Errorf("leave %q: err = %v", f, err)
		}
	}
	memItems(t, repoDir, cache, mem)
	_, _ = TakeHarvest(repoDir, projDir, cache, mem, "gitea.md", HarvestTake{})
	_, _ = TakeHarvest(repoDir, projDir, cache, mem, "me.md", HarvestTake{}) // refused
	_ = LeaveHarvest(repoDir, cache, mem, "home.md")
	after := memSnapshot(t, mem)
	if len(before) != len(after) {
		t.Fatalf("files %d -> %d", len(before), len(after))
	}
	for f, v := range before {
		if after[f] != v {
			t.Errorf("%s changed", f)
		}
	}
}
