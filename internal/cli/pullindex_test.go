package cli

import (
	"database/sql"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/index"
)

// F-0805 crit. 13: cerne pull with nothing new keeps the index it has and
// records the sync.
func TestPullKeepsTheIndexAndRecordsTheSync(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newFeature(t, projDir, "Parcelamento", 1)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	db, err := sql.Open("sqlite", indexPathFor(repoDir))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Only a whole build removes this row.
	if _, err := db.Exec(`INSERT INTO meta (key, value) VALUES ('sentinel', '1')`); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour).Truncate(time.Second)
	now = func() time.Time { return later }
	t.Cleanup(func() { now = time.Now })
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("second pull: %v\n%s", err, out)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM meta WHERE key = 'sentinel'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the second pull built the index whole (sentinel rows %d, %v)", n, err)
	}
	if at, ok, err := index.SyncedAt(indexPathFor(repoDir)); err != nil || !ok || !at.Equal(later) {
		t.Fatalf("SyncedAt = %v, %v, %v, want %v", at, ok, err, later)
	}
}
