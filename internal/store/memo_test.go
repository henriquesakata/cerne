package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0777 crit. 1, 2: a command reads an entity list and the event log once;
// a write of its own, or Forget, reads them again, and nothing is kept after it.
func TestRememberReadsOnce(t *testing.T) {
	dir := t.TempDir()
	note := func(id string) {
		t.Helper()
		if err := SaveNote(dir, Note{ID: id, Title: id, State: domain.NoteActive}); err != nil {
			t.Fatal(err)
		}
	}
	// outside changes the backend behind the store's back, as another process does.
	outside := func() {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, "entities", "notes", "N-0001.json")); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (int, int) {
		t.Helper()
		notes, err := LoadAllNotes(dir)
		if err != nil {
			t.Fatal(err)
		}
		events, err := ReadEvents(dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(notes), len(events)
	}
	note("N-0001")
	release := Remember()
	count()
	outside()
	if n, _ := count(); n != 1 {
		t.Fatalf("read again while remembered: %d notes", n)
	}
	note("N-0002")
	if err := AppendEvent(dir, domain.Event{EntityID: "N-0002", Type: "note.added", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if n, e := count(); n != 1 || e != 1 {
		t.Fatalf("after a write: %d notes, %d events", n, e)
	}
	note("N-0001")
	count()
	outside()
	Forget()
	if n, _ := count(); n != 1 {
		t.Fatalf("after Forget: %d notes", n)
	}
	release()
	note("N-0001")
	count()
	outside()
	if n, _ := count(); n != 1 {
		t.Fatalf("after release: %d notes", n)
	}
}

// F-0800 crit. 10: the whole log and the events of one type come from one read
// of the files.
func TestRememberReadsTheEventFilesOnce(t *testing.T) {
	dir := t.TempDir()
	for _, typ := range []string{"note.added", "feature.started"} {
		if err := AppendEvent(dir, domain.Event{EntityID: "N-0001", Type: typ, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	defer Remember()()
	if one, err := ReadEventsOfType(dir, "note.added"); err != nil || len(one) != 1 {
		t.Fatalf("one type: %d events, %v", len(one), err)
	}
	if err := os.RemoveAll(filepath.Join(dir, eventsSubdir)); err != nil { // as another process would
		t.Fatal(err)
	}
	if all, err := ReadEvents(dir); err != nil || len(all) != 2 {
		t.Fatalf("the files were read again: %d events, %v", len(all), err)
	}
}
