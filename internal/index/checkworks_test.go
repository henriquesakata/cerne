package index

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// B-0197: a database another writer holds is told apart from an index that
// lacks the tables.
func TestCheckWorksTellsBusyFromMissing(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(t.TempDir(), dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	if has, err := CheckWorks(dbPath); has || !errors.Is(err, ErrBusy) {
		t.Errorf("CheckWorks on a busy index = %v, %v, want false, ErrBusy", has, err)
	}
	if _, err := db.Exec(`ROLLBACK; DROP TABLE passages`); err != nil {
		t.Fatal(err)
	}
	if has, err := CheckWorks(dbPath); has || err != nil {
		t.Errorf("CheckWorks without passages = %v, %v, want false, nil", has, err)
	}
}
