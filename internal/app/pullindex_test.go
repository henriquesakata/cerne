package app

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

func indexExec(t *testing.T, db, q string) {
	t.Helper()
	conn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// plant leaves a row in meta that only a whole build removes.
func plant(t *testing.T, db string) {
	t.Helper()
	indexExec(t, db, `INSERT OR REPLACE INTO meta (key, value) VALUES ('sentinel', '1')`)
}

func rebuiltWhole(t *testing.T, db string) bool {
	t.Helper()
	conn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM meta WHERE key = 'sentinel'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 0
}

func syncedAt(t *testing.T, db string) time.Time {
	t.Helper()
	at, ok, err := index.SyncedAt(db)
	if err != nil || !ok {
		t.Fatalf("SyncedAt = %v, %v", ok, err)
	}
	return at
}

// F-0805 crit. 13: the pull updates the index to the same rows a whole build
// has, and records when it synced.
func TestPullIndexUpdatesWhatChanged(t *testing.T) {
	_, repoDir, _, _ := remintFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	commitBackend(t, repoDir)
	if err := PullIndex(repoDir, db, now); err != nil {
		t.Fatal(err)
	}
	note := func(title string, state domain.NoteState, informs ...string) func() {
		return func() { saveNoteInforming(t, repoDir, "N-0001", title, state, informs...) }
	}
	lessons := func(body string) func() {
		return func() {
			page := lessonsPath(repoDir, "hooks")
			if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(page, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	spec := FeatureDocPath(repoDir, "F-0002", "spec.md")
	for i, step := range []struct {
		name  string
		write func()
	}{
		{"nothing new", func() {}},
		{"card created", func() {
			seedFeatureInState(t, repoDir, "F-0002", domain.StateImplemented, "spec.md", "result.md")
		}},
		{"note created", note("uma nota", domain.NoteActive, "F-0002")},
		{"card edited", func() {
			if err := os.WriteFile(spec, []byte("# Doc\n\nzebra listrada\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"note edited, informing no card", note("outra nota", domain.NoteActive)},
		{"note informs again", note("outra nota", domain.NoteActive, "F-0002")},
		{"note retired", note("outra nota", domain.NoteSuperseded, "F-0002")},
		{"event of a card", func() {
			if err := store.AppendEvent(repoDir, criticEv("e-1", "F-0002", "1", "2", `["a","b"]`)); err != nil {
				t.Fatal(err)
			}
		}},
		{"card moved under a parent", func() {
			f, err := store.LoadFeature(repoDir, "F-0002")
			if err != nil {
				t.Fatal(err)
			}
			f.Parent = "F-0001"
			if err := store.SaveFeature(repoDir, f); err != nil {
				t.Fatal(err)
			}
		}},
		{"lessons page created", lessons("# hooks\n\nprimeira\n")},
		{"lessons page edited", lessons("# hooks\n\nsegunda\n")},
		{"card removed", func() {
			for _, p := range []string{filepath.Join(repoDir, "entities", "features", "F-0002.json"), filepath.Dir(spec)} {
				if err := os.RemoveAll(p); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{"work created", func() {
			if err := store.SaveWork(repoDir, store.Work{ID: "W-0001", Title: "tarefa", State: domain.WorkActive}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		plant(t, db)
		step.write()
		commitBackend(t, repoDir)
		at := now.Add(time.Duration(i+1) * time.Hour)
		if err := PullIndex(repoDir, db, at); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if rebuiltWhole(t, db) {
			t.Errorf("%s: the index was built whole", step.name)
		}
		if got := syncedAt(t, db); step.name == "nothing new" && !got.Equal(at) {
			t.Errorf("%s: synced at %v, want %v", step.name, got, at)
		}
		sameAsRebuilt(t, repoDir, db, step.name)
	}
}

// F-0805 crit. 14: each case that a update cannot answer builds the index whole.
func TestPullIndexRebuildsWhole(t *testing.T) {
	_, repoDir, _, _ := remintFixture(t)
	commitBackend(t, repoDir)
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		break_  func(db string)
		rebuilt bool
	}{
		"nothing wrong": {func(string) {}, false},
		"built 7 days ago": {func(db string) {
			indexExec(t, db, `UPDATE meta SET value = '2026-12-23T09:00:00Z' WHERE key = 'rebuilt_at'`)
		}, false},
		"built more than 7 days ago": {func(db string) {
			indexExec(t, db, `UPDATE meta SET value = '2026-12-23T08:59:59Z' WHERE key = 'rebuilt_at'`)
		}, true},
		"built in the future": {func(db string) {
			indexExec(t, db, `UPDATE meta SET value = '2027-01-01T00:00:00Z' WHERE key = 'rebuilt_at'`)
		}, true},
		"no build date": {func(db string) {
			indexExec(t, db, `DELETE FROM meta WHERE key = 'rebuilt_at'`)
		}, true},
		"an older schema": {func(db string) {
			indexExec(t, db, `UPDATE meta SET value = '1' WHERE key = 'experiences'`)
		}, true},
		"an older schema, without a trigger table": {func(db string) {
			indexExec(t, db, `DROP TABLE caveat_when`)
		}, true},
		"an entity missing": {func(db string) {
			indexExec(t, db, `DELETE FROM entity_rows WHERE entity_id = 'F-0001'`)
		}, true},
		"an entity too many": {func(db string) {
			indexExec(t, db, `INSERT INTO entity_rows (entity_id, tbl, row) VALUES ('N-9999', 'docs', 9999)`)
		}, true},
		// F-0822 crit. 2
		"an older schema, without the places of the rows": {func(db string) {
			indexExec(t, db, `DROP TABLE entity_rows`)
		}, true},
		"written by an older cerne": {func(db string) {
			indexExec(t, db, `UPDATE meta SET value = 'another' WHERE key = 'rows_head'`)
		}, true},
		"a commit that is not an ancestor": {func(db string) {
			head, err := gitback.HeadSHA(repoDir)
			if err != nil {
				t.Fatal(err)
			}
			saveNoteInforming(t, repoDir, "N-0009", "de outro lado", domain.NoteActive)
			commitBackend(t, repoDir)
			if err := index.Rebuild(repoDir, db, now); err != nil {
				t.Fatal(err)
			}
			plant(t, db)
			if err := gitback.ResetHard(repoDir, head); err != nil {
				t.Fatal(err)
			}
			store.Forget()
		}, true},
	} {
		db := filepath.Join(t.TempDir(), "index.db")
		if err := index.Rebuild(repoDir, db, now); err != nil {
			t.Fatal(err)
		}
		plant(t, db)
		c.break_(db)
		if err := PullIndex(repoDir, db, now); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := rebuiltWhole(t, db); got != c.rebuilt {
			t.Errorf("%s: built whole = %v, want %v", name, got, c.rebuilt)
		}
		if !c.rebuilt {
			continue
		}
		sameAsRebuilt(t, repoDir, db, name)
	}
}

// F-0822 crit. 2: an older cerne moved the rows of a card and left every mark
// right; the next pull that touches the card builds the index whole.
func TestPullIndexRebuildsWhenRowsMoved(t *testing.T) {
	_, repoDir, _, _ := remintFixture(t)
	commitBackend(t, repoDir)
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := index.Rebuild(repoDir, db, now); err != nil {
		t.Fatal(err)
	}
	plant(t, db)
	indexExec(t, db, `INSERT INTO docs (entity_id, title) VALUES ('F-0001', 'x');
		DELETE FROM docs WHERE rowid = (SELECT min(rowid) FROM docs WHERE entity_id = 'F-0001')`)
	saveNoteInforming(t, repoDir, "N-0008", "uma nota", domain.NoteActive, "F-0001")
	seedFeatureInState(t, repoDir, "F-0001", domain.StateImplemented, "spec.md", "result.md")
	commitBackend(t, repoDir)
	if err := PullIndex(repoDir, db, now); err != nil {
		t.Fatal(err)
	}
	if !rebuiltWhole(t, db) {
		t.Error("the index was updated over rows it does not know")
	}
	sameAsRebuilt(t, repoDir, db, "after")
}

// F-0805 crit. 14: with no index the pull builds it, also for a backend with no
// commit; a build that fails is the pull's error.
func TestPullIndexBuildsAndReportsFailure(t *testing.T) {
	repoDir := t.TempDir()
	if _, err := git.PlainInit(repoDir, false); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := PullIndex(repoDir, db, time.Now()); err != nil {
		t.Fatalf("empty backend: %v", err)
	}
	if _, ok := index.RebuiltAt(db); !ok {
		t.Fatal("empty backend: no index built")
	}
	_, seeded, _, _ := remintFixture(t)
	dir := filepath.Join(t.TempDir(), "index.db")
	if err := os.MkdirAll(dir, 0o755); err != nil { // a directory where the file should be
		t.Fatal(err)
	}
	if err := PullIndex(seeded, dir, time.Now()); err == nil {
		t.Fatal("an index that cannot be built must fail the pull")
	}
}
