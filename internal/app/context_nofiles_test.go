package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// nofilesFixture is contextFixture plus two delivered features whose results
// cite files, one of T-0002's component and one of
// another, with the index rebuilt: the setup that once made a files block.
func nofilesFixture(t *testing.T) string {
	t.Helper()
	repo := contextFixture(t)
	now := time.Now().UTC()
	for id, c := range map[string][2]string{"F-0090": {"cli", "internal/cli/x.go"}, "F-0091": {"billing", "internal/billing/y.go"}} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Delivered " + id, State: domain.StateDone, Components: []string{c[0]}, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		res := filepath.Join(repo, "content", "features", id, "result.md")
		if err := os.MkdirAll(filepath.Dir(res), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(res, []byte("# R\n\n## O que mudou\n\n- `"+c[1]+"`\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := index.Rebuild(repo, filepath.Join(filepath.Dir(repo), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repo
}

// F-0682 crit. 4
func TestTaskContextHasNoFilesBlock(t *testing.T) {
	repo := nofilesFixture(t)
	p, err := TaskContext(repo, "T-0002", DefaultContextBudget)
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
	repo := nofilesFixture(t)
	full, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	// One byte under the whole text: the first thing to go is the last item, ring (d).
	p, err := TaskContext(repo, "T-0002", (len(full.Text())-1)/4)
	if err != nil {
		t.Fatal(err)
	}
	if p.Omitted["d"] == 0 || len(p.Items) >= len(full.Items) {
		t.Fatalf("items %d of %d, left out %v; want ring (d) cut first", len(p.Items), len(full.Items), p.Omitted)
	}
}
