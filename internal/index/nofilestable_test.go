package index

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func hasFilesTable(t *testing.T, dbPath string) bool {
	t.Helper()
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'feature_files'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// F-0682 crit. 5
func TestRebuildDropsTheFilesTableOfAnOldIndex(t *testing.T) {
	repo := seedBackend(t)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if hasFilesTable(t, db) {
		t.Fatal("a fresh Rebuild created feature_files")
	}

	// An index built before F-0682: the table is there, with rows.
	conn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`CREATE TABLE feature_files (entity_id TEXT, path TEXT); INSERT INTO feature_files VALUES ('F-0001', 'a.go')`); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	if err := Update(repo, db, []string{"F-0002"}, time.Time{}); err != nil {
		t.Fatalf("Update on an old index: %v", err)
	}
	if res, err := Search(db, "Pix", 5); err != nil || len(res) == 0 {
		t.Fatalf("Search on an old index: %v, %d results", err, len(res))
	}

	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if hasFilesTable(t, db) {
		t.Fatal("Rebuild left feature_files of the old index")
	}
}
