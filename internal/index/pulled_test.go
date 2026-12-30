package index

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0805 crit. 14: the index says when it was last built whole.
func TestRebuiltAt(t *testing.T) {
	repoDir := seedBackend(t)
	db := filepath.Join(t.TempDir(), "index.db")
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	if err := Rebuild(repoDir, db, at); err != nil {
		t.Fatal(err)
	}
	if got, ok := RebuiltAt(db); !ok || !got.Equal(at) {
		t.Fatalf("RebuiltAt = %v, %v, want %v", got, ok, at)
	}
	if err := Update(repoDir, db, []string{"N-0001"}, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, ok := RebuiltAt(db); !ok || !got.Equal(at) {
		t.Fatalf("after an update: RebuiltAt = %v, %v, want %v", got, ok, at)
	}
	// With no pull time (a search's first build), the build is of now.
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, ok := RebuiltAt(db); !ok || got.IsZero() {
		t.Fatalf("built with no pull time: RebuiltAt = %v, %v", got, ok)
	}
}

// F-0805 crit. 14: the listing of file names names what collectRows and
// collectWorkRows read, of every kind.
func TestSameEntitiesListsWhatTheRowsRead(t *testing.T) {
	repoDir := seedBackend(t)
	for _, f := range []string{
		"entities/runbooks/RB-0001.json", "entities/historicals/H-0001.json", "entities/research/Q-0001.json",
		"entities/caveats/CV-0001.json", "entities/works/W-0001.json", "entities/notes/N-0007.json",
	} {
		path := filepath.Join(repoDir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		id := filepath.Base(f[:len(f)-len(".json")])
		if err := os.WriteFile(path, []byte(`{"id":"`+id+`","title":"t","state":"active"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	page := filepath.Join(repoDir, "content", "wiki", "lessons", "cli.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("# Lessons of cli\n\ntext\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store.Forget()
	rows, err := collectRows(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	works, err := collectWorkRows(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, r := range rows {
		want = append(want, r.entityID)
	}
	for _, w := range works {
		want = append(want, w.id)
	}
	slices.Sort(want)
	want = slices.Compact(want)
	got, err := entityFiles(repoDir)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("entityFiles = %v, %v\nrows read  = %v", got, err, want)
	}

	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !SameEntities(repoDir, db) {
		t.Fatal("a fresh index must hold the entities of the clone")
	}
	for _, gone := range []string{"entities/works/W-0001.json", "content/wiki/lessons/cli.md"} {
		path := filepath.Join(repoDir, filepath.FromSlash(gone))
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if SameEntities(repoDir, db) {
			t.Errorf("%s removed: the index holds one too many", gone)
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	saveNoteT(t, repoDir, "N-0099", "nova")
	if SameEntities(repoDir, db) {
		t.Error("a new note: the index holds one too few")
	}
}
