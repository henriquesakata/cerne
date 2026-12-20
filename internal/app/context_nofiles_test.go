package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// nofilesFixture is contextFixture plus two delivered features whose results
// cite files that exist in a project tree, one of T-0002's component and one of
// another, with the index rebuilt: the setup that once made a files block.
func nofilesFixture(t *testing.T) (repo, root string) {
	t.Helper()
	repo = contextFixture(t)
	root = filepath.Join(filepath.Dir(repo), "tree")
	now := time.Now().UTC()
	for id, c := range map[string][2]string{"F-0090": {"cli", "internal/cli/x.go"}, "F-0091": {"billing", "internal/billing/y.go"}} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Delivered " + id, State: domain.StateDone, Components: []string{c[0]}, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(repo, "content", "features", id, "result.md"), "# R\n\n## O que mudou\n\n- `"+c[1]+"`\n")
		writeFile(t, filepath.Join(root, filepath.FromSlash(c[1])), "package x\n")
	}
	if err := index.Rebuild(repo, filepath.Join(filepath.Dir(repo), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repo, root
}

// F-0682 crit. 4
func TestTaskContextHasNoFilesBlock(t *testing.T) {
	repo, root := nofilesFixture(t)
	p, err := TaskContext(repo, root, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	txt := p.Text()
	if strings.Contains(txt, "## files") || strings.Contains(txt, "files to start reading") {
		t.Fatalf("the text still has the files block:\n%s", txt)
	}
	js, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), `"files"`) || strings.Contains(string(js), "omitted_files") {
		t.Fatalf("the JSON still has the files keys:\n%s", js)
	}
}

// F-0682 crit. 4
func TestTaskContextBudgetCutsRingDFirst(t *testing.T) {
	repo, root := nofilesFixture(t)
	full, err := TaskContext(repo, root, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	// One byte under the whole text: the first thing to go is the last item, ring (d).
	p, err := TaskContext(repo, root, "T-0002", (len(full.Text())-1)/4)
	if err != nil {
		t.Fatal(err)
	}
	if p.Omitted["d"] == 0 || len(p.Items) >= len(full.Items) {
		t.Fatalf("items %d of %d, left out %v; want ring (d) cut first", len(p.Items), len(full.Items), p.Omitted)
	}
}
