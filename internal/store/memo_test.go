package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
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

// keptLists is a backend with one note, one work and one idea, each read once
// with keeping on, and how many of each kind a read gives after that.
func keptLists(t *testing.T) (dir string, locks *uint64, count func() [3]int) {
	t.Helper()
	dir, locks = t.TempDir(), new(uint64)
	if err := errors.Join(
		SaveNote(dir, Note{ID: "N-0001", Title: "n", State: domain.NoteActive}),
		SaveWork(dir, Work{ID: "W-0001", Title: "w", State: domain.WorkActive}),
		SaveIdea(dir, Idea{ID: "I-0001", Title: "i"}),
	); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(KeepEvents(func() uint64 { return *locks }))
	t.Cleanup(Remember())
	count = func() [3]int {
		t.Helper()
		notes, err := LoadAllNotes(dir)
		works, werr := LoadAllWorks(dir)
		ideas, ierr := LoadAllIdeas(dir)
		if err := errors.Join(err, werr, ierr); err != nil {
			t.Fatal(err)
		}
		return [3]int{len(notes), len(works), len(ideas)}
	}
	if n := count(); n != [3]int{1, 1, 1} {
		t.Fatalf("first read: %v", n)
	}
	return dir, locks, count
}

// F-0826 crit. 1: saving an item makes only its own list old, and an event or a
// document makes none.
func TestAWriteForgetsOnlyItsOwnList(t *testing.T) {
	dir, _, count := keptLists(t)
	for _, kind := range []string{"notes", "works", "ideas"} { // as another process would
		if err := os.RemoveAll(filepath.Join(dir, "entities", kind)); err != nil {
			t.Fatal(err)
		}
	}
	if err := AppendEvent(dir, domain.Event{EntityID: "N-0001", Type: "note.added", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := SaveHandoffContent(dir, "HO-0001", "text"); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != [3]int{1, 1, 1} {
		t.Fatalf("after an event and a document: %v", n)
	}
	if err := errors.Join(SaveNote(dir, Note{ID: "N-0002"}), SaveNote(dir, Note{ID: "N-0003"})); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != [3]int{2, 1, 1} {
		t.Fatalf("after two notes: %v", n)
	}
	if err := deleteEntity(dir, worksSubdir, "W-0001"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if n := count(); n != [3]int{2, 0, 1} {
		t.Fatalf("after a work was deleted: %v", n)
	}
}

// F-0826 crit. 3: what another process wrote before a lock was taken is read
// after it.
func TestALockMakesEveryListOld(t *testing.T) {
	dir, locks, count := keptLists(t)
	if err := os.RemoveAll(filepath.Join(dir, "entities")); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != [3]int{1, 1, 1} {
		t.Fatalf("with no lock: %v", n)
	}
	*locks++
	if n := count(); n != [3]int{} {
		t.Fatalf("after the lock: %v", n)
	}
}

// F-0826 crit. 1: the list that fails on an unreadable file and the one that
// leaves it out come from one read.
func TestBothFormsOfAListComeFromOneRead(t *testing.T) {
	dir, _, _ := keptLists(t)
	if err := SaveIdea(dir, Idea{ID: "I-0002"}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "entities", "ideas", "I-0001.json")
	if err := os.WriteFile(bad, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAllIdeas(dir); err == nil {
		t.Fatal("unreadable file: no error")
	}
	if err := os.RemoveAll(filepath.Dir(bad)); err != nil {
		t.Fatal(err)
	}
	if ideas, err := LoadReadableIdeas(dir); err != nil || len(ideas) != 1 || ideas[0].ID != "I-0002" {
		t.Fatalf("readable: %v, %v", ideas, err)
	}
	if _, err := LoadAllIdeas(dir); err == nil {
		t.Fatal("the error was not kept")
	}
}

// F-0826 crit. 1, 3: a reader waits for the read under way instead of making
// its own, and a read that began before a write is not what the next one gets.
func TestAReadUnderWayIsSharedAndNeverOutlivesAWrite(t *testing.T) {
	defer Remember()()
	began, goOn := make(chan bool), make(chan bool)
	reads := atomic.Int64{}
	read := func() int {
		n, err := remembered("works", "x", func() (int, error) {
			n := int(reads.Add(1))
			if n == 1 {
				began <- true
				<-goOn
			}
			return n, nil
		})
		if err != nil {
			t.Error(err)
		}
		return n
	}
	got := make(chan int, 2)
	go func() { got <- read() }()
	<-began
	go func() { got <- read() }()
	// The second has asked once it waits on the first's lock, or reads by itself.
	for buf := make([]byte, 1<<20); reads.Load() == 1 && !strings.Contains(string(buf[:runtime.Stack(buf, true)]), "[sync.Mutex.Lock"); {
		time.Sleep(time.Millisecond)
	}
	close(goOn)
	if a, b := <-got, <-got; a != 1 || b != 1 {
		t.Fatalf("two readers at once got the reads %d and %d", a, b)
	}

	reads.Store(0)
	forget("works")
	began, goOn = make(chan bool), make(chan bool)
	go func() { got <- read() }()
	<-began
	forget("works") // a write, while the first reads
	close(goOn)
	<-got
	if n := read(); n != 2 {
		t.Fatalf("after the write, read %d was used", n)
	}
}
