package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0682 crit. 4
func TestContextCmdJSONHasNoFiles(t *testing.T) {
	projDir := contextProject(t)
	deliveredNeighbour(t, projDir, filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo"))
	raw := mustCerne(t, "context", "F-0001", "--json", "--dir", projDir)
	if strings.Contains(raw, `"files"`) || strings.Contains(raw, "omitted_files") {
		t.Fatalf("--json still carries the files keys:\n%s", raw)
	}
}

// deliveredNeighbour adds to contextProject's cached backend a delivered
// feature of component gitea whose result cites a file that exists in the
// project, and rebuilds the index the package reads.
func deliveredNeighbour(t *testing.T, projDir, repoDir string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0002", Title: "Earlier work", State: domain.StateDone, Components: []string{"gitea"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// A second result, of another component, so the file is not cited by every
	// result with the section (its weight would be zero).
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0003", Title: "Elsewhere", State: domain.StateDone, Components: []string{"billing"}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for id, cites := range map[string]string{"F-0002": "- `internal/forge/api.go`\n", "F-0003": "- `internal/billing/x.go`\n"} {
		res := filepath.Join(repoDir, "content", "features", id, "result.md")
		if err := os.MkdirAll(filepath.Dir(res), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(res, []byte("## O que mudou\n\n"+cites), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(projDir, "internal", "forge", "api.go")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("package forge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := index.Rebuild(repoDir, filepath.Join(filepath.Dir(repoDir), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
}
