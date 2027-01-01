package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0800 crit. 11: read in parallel, a list keeps its order, and a file that
// does not read gives the error of the first one in that order, or is left out
// when the caller skips them.
func TestReadEntitiesInParallel(t *testing.T) {
	dir := t.TempDir()
	const n = 300
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("N-%04d", i)
		if err := SaveNote(dir, Note{ID: id, Title: id, State: domain.NoteActive}); err != nil {
			t.Fatal(err)
		}
	}
	notes := filepath.Join(dir, "entities", "notes")
	list, err := loadEntities[Note](dir, notesSubdir, false)
	if err != nil || len(list) != n {
		t.Fatalf("%d notes, %v", len(list), err)
	}
	for i, note := range list {
		if want := fmt.Sprintf("N-%04d", i+1); note.ID != want {
			t.Fatalf("position %d is %s, want %s", i, note.ID, want)
		}
	}
	for id, body := range map[string]string{"N-0250": "{", "N-0100": `{"id": 7}`} {
		if err := os.WriteFile(filepath.Join(notes, id+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, want := readEntity[Note](filepath.Join(notes, "N-0100.json"), "N-0100")
	for range 20 {
		if list, err := loadEntities[Note](dir, notesSubdir, false); list != nil || err == nil || err.Error() != want.Error() {
			t.Fatalf("got %d notes and %v, want the error of N-0100: %v", len(list), err, want)
		}
	}
	list, err = loadEntities[Note](dir, notesSubdir, true)
	if err != nil || len(list) != n-2 || list[98].ID != "N-0099" || list[99].ID != "N-0101" {
		t.Fatalf("skipping the unreadable: %d notes, %v", len(list), err)
	}
}
