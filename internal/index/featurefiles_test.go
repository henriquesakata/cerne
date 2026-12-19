package index

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func saveResult(t *testing.T, repoDir, id string, state domain.FeatureState, result string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "t " + id, State: state, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repoDir, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(result), 0o644); err != nil {
		t.Fatal(err)
	}
}

const resultPT = "# R\n\n## Resultado\n\nver `internal/z/out.go`.\n\n## O que mudou\n\n- `internal/a/x.go:12` e `internal/a/x.go`\n- `ui/src/Y.tsx`, `internal/a/dir`, `https://h/a/b.go`\n\n## Débitos e follow-ups\n\n`internal/a/later.go`\n"

func rebuilt(t *testing.T, repoDir string) string {
	t.Helper()
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// F-0672 crit. 1
func TestChangedFilesRebuild(t *testing.T) {
	repoDir := t.TempDir()
	saveResult(t, repoDir, "F-0001", domain.StateDone, resultPT)
	saveResult(t, repoDir, "F-0002", domain.StateInDevelopment, resultPT)
	saveResult(t, repoDir, "F-0003", domain.StateImplemented, "## What changed\n\n`internal/a/x.go` and `cmd/m.go`\n")
	saveResult(t, repoDir, "F-0004", domain.StateDone, "## O que mudou\n\nnenhum arquivo.\n") // section, no path: counts in n
	saveResult(t, repoDir, "F-0005", domain.StateDone, "## Resultado\n\n`internal/a/x.go`\n")  // no section: not in n
	got, n, err := ChangedFiles(rebuilt(t, repoDir))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"internal/a/x.go": {"F-0001", "F-0003"},
		"ui/src/Y.tsx":    {"F-0001"},
		"cmd/m.go":        {"F-0003"},
	}
	if !reflect.DeepEqual(got, want) || n != 3 {
		t.Fatalf("got %v n=%d, want %v n=3", got, n, want)
	}
}

// F-0672 crit. 1
func TestChangedFilesUpdateAndOldIndex(t *testing.T) {
	repoDir := t.TempDir()
	saveResult(t, repoDir, "F-0001", domain.StateDone, resultPT)
	db := rebuilt(t, repoDir)
	saveResult(t, repoDir, "F-0001", domain.StateDone, "## O que mudou\n\n`internal/b/new.go`\n")
	if err := Update(repoDir, db, []string{"F-0001"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	got, _, _ := ChangedFiles(db)
	if want := map[string][]string{"internal/b/new.go": {"F-0001"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after Update: %v, want %v", got, want)
	}
	conn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`DROP TABLE feature_files`); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if got, n, err := ChangedFiles(db); got != nil || n != 0 || err != nil {
		t.Fatalf("old index: %v %d %v", got, n, err)
	}
	if err := Update(repoDir, db, []string{"F-0001"}, time.Time{}); !errors.Is(err, errNoFilesTable) {
		t.Fatalf("Update on an index without feature_files = %v, want errNoFilesTable", err)
	}
}

// F-0672 crit. 1: Update drops the rows of a feature that leaves
// implemented/done, and of one whose result is gone.
func TestChangedFilesUpdateRemovesRows(t *testing.T) {
	repoDir := t.TempDir()
	saveResult(t, repoDir, "F-0001", domain.StateDone, "## O que mudou\n\n`internal/a/x.go`\n")
	saveResult(t, repoDir, "F-0002", domain.StateImplemented, "## O que mudou\n\n`internal/a/x.go` `internal/b/y.go`\n")
	db := rebuilt(t, repoDir)

	// F-0001 is reverted to development: its result stays on disk, its rows leave.
	saveResult(t, repoDir, "F-0001", domain.StateInDevelopment, "## O que mudou\n\n`internal/a/x.go`\n")
	if err := Update(repoDir, db, []string{"F-0001"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	got, n, _ := ChangedFiles(db)
	if want := map[string][]string{"internal/a/x.go": {"F-0002"}, "internal/b/y.go": {"F-0002"}}; !reflect.DeepEqual(got, want) || n != 1 {
		t.Fatalf("after a state change: %v n=%d, want %v n=1", got, n, want)
	}

	// F-0002's result is deleted: its rows leave too.
	if err := os.Remove(filepath.Join(repoDir, "content", "features", "F-0002", "result.md")); err != nil {
		t.Fatal(err)
	}
	if err := Update(repoDir, db, []string{"F-0002"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, n, _ := ChangedFiles(db); len(got) != 0 || n != 0 {
		t.Fatalf("after the result was deleted: %v n=%d, want nothing", got, n)
	}
}
