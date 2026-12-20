package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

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

// F-0672 crit. 6; F-0680 crit. 3
func TestContextCmdFiles(t *testing.T) {
	projDir := contextProject(t)
	// contextProject's clone sits next to the index under the cache dir.
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")

	var empty app.TaskPack
	raw := mustCerne(t, "context", "F-0001", "--json", "--dir", projDir)
	if err := json.Unmarshal([]byte(raw), &empty); err != nil || empty.Files == nil || len(empty.Files) != 0 || !strings.Contains(raw, `"files": []`) {
		t.Fatalf("no delivered neighbour: files must be [] in --json: %v\n%s", err, raw)
	}
	if strings.Contains(mustCerne(t, "context", "F-0001", "--dir", projDir), "## files") {
		t.Fatal("the text shows a files block with nothing to list")
	}

	deliveredNeighbour(t, projDir, repoDir)
	var p app.TaskPack
	if err := json.Unmarshal([]byte(mustCerne(t, "context", "F-0001", "--json", "--dir", projDir)), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 1 || p.Files[0].Path != "internal/forge/api.go" || len(p.Files[0].Features) != 1 || p.Files[0].Features[0] != "F-0002" || p.Files[0].Total != 1 {
		t.Fatalf("files = %+v", p.Files)
	}
	out := mustCerne(t, "context", "F-0001", "--dir", projDir)
	if !strings.Contains(out, "\n## files (changed by delivered features sharing a component; start reading here)\ninternal/forge/api.go — F-0002\n") {
		t.Fatalf("text lacks the files block:\n%s", out)
	}
}
