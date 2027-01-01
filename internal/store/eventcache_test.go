package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// wholeRead is an event log of one file, read once with keeping on. locks is the
// lock count the store asks for.
func wholeRead(t *testing.T) (dir, file string, locks *uint64) {
	t.Helper()
	dir, locks = t.TempDir(), new(uint64)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, typ := range []string{"note.added", "idea.captured", "feature.started"} {
		if err := AppendEvent(dir, domain.Event{EntityID: "N-0001", Type: typ, At: at, Payload: map[string]string{"k": "v"}}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(KeepEvents(func() uint64 { return *locks }))
	if n := len(mustRead(t, dir)); n != 2 {
		t.Fatalf("first read: %d events", n)
	}
	return dir, filepath.Join(dir, eventsSubdir, "2026-01.ndjson"), locks
}

func mustRead(t *testing.T, dir string) []domain.Event {
	t.Helper()
	events, err := ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

// rewrite replaces old by new, of the same size, in file and stamps it at mtime
// plus later: what another process does.
func rewrite(t *testing.T, file, old, new string, later time.Duration) {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	at := info.ModTime().Add(later)
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
}

// F-0822 crit. 7: unchanged files are not decoded again; a changed time, or a
// lock taken since, reads them again.
func TestKeptEventsAreReadAgainAfterAChange(t *testing.T) {
	dir, file, locks := wholeRead(t)
	rewrite(t, file, "note.added", "note.edits", 0)
	if typ := mustRead(t, dir)[0].Type; typ != "note.added" {
		t.Fatalf("decoded again although name, size and time are the same: %s", typ)
	}
	*locks++
	if typ := mustRead(t, dir)[0].Type; typ != "note.edits" {
		t.Fatalf("after the lock was taken: %s", typ)
	}
	rewrite(t, file, "note.edits", "note.moved", time.Second)
	if typ := mustRead(t, dir)[0].Type; typ != "note.moved" {
		t.Fatalf("same size, new time: %s", typ)
	}
}

// F-0822 crit. 7: an event this process appends is in the next read.
func TestKeptEventsSeeAnAppend(t *testing.T) {
	dir, _, _ := wholeRead(t)
	if err := AppendEvent(dir, domain.Event{EntityID: "N-0002", Type: "note.added", At: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	if n := len(mustRead(t, dir)); n != 3 {
		t.Fatalf("after an append: %d events", n)
	}
}

// F-0822 crit. 7: what one reader does to its events is not in another's, and
// one type or prefix comes from the whole log already decoded.
func TestKeptEventsAreNotDamagedByAReader(t *testing.T) {
	dir, file, _ := wholeRead(t)
	rewrite(t, file, "feature.started", "feature.xxxxxxx", 0) // a second decode would show it
	for range 2 {
		ideas, err := ReadEventsOfPrefix(dir, "idea.")
		if err != nil || len(ideas) != 1 || ideas[0].Type != "idea.captured" {
			t.Fatalf("prefix: %v, %v", ideas, err)
		}
		one, err := ReadEventsOfType(dir, "feature.started")
		if err != nil || len(one) != 1 || one[0].Type != "feature.started" {
			t.Fatalf("type: %v, %v", one, err)
		}
		events := mustRead(t, dir)
		if len(events) != 2 || events[0].Type != "note.added" || events[1].Type != "feature.started" {
			t.Fatalf("whole: %v", events)
		}
		slices.Reverse(events)
		_ = append(events[:0], domain.Event{Type: "x"})
		all, err := ReadAllEvents(dir)
		if err != nil || len(all) != 3 || all[0].Type != "note.added" || all[1].Type != "idea.captured" {
			t.Fatalf("all: %v, %v", all, err)
		}
		all[0].Type = "x"
		ideas[0].Type, one[0].Type = "x", "x"
	}
}

// F-0822 crit. 7: a torn line fails as it did, every time it is read.
func TestKeptEventsStillFailOnATornLine(t *testing.T) {
	dir, file, _ := wholeRead(t)
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"type":"note.added"`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := ReadEvents(dir); err == nil {
			t.Fatal("torn line read without error")
		}
	}
}

// F-0822 crit. 7: reads by type, by prefix and of the whole log come from one
// read of the files: what is on disk after it is not opened.
func TestKeptEventsOpenTheFilesOnce(t *testing.T) {
	dir := t.TempDir()
	for _, typ := range []string{"note.added", "idea.captured", "feature.started"} {
		if err := AppendEvent(dir, domain.Event{EntityID: "N-0001", Type: typ, At: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	defer KeepEvents(func() uint64 { return 0 })()
	if one, err := ReadEventsOfType(dir, "note.added"); err != nil || len(one) != 1 {
		t.Fatalf("first type: %v, %v", one, err)
	}
	file := filepath.Join(dir, eventsSubdir, "2026-01.ndjson")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	rewrite(t, file, "{", "x", 0) // torn from now on, same size and time
	if after, err := os.Stat(file); err != nil || after.Size() != info.Size() {
		t.Fatalf("size moved: %v", err)
	}
	rewrite(t, file, "feature.started", "feature.xxxxxxx", 0)
	rewrite(t, file, "idea.captured", "idea.xxxxxxxx", 0)
	if one, err := ReadEventsOfType(dir, "feature.started"); err != nil || len(one) != 1 {
		t.Fatalf("second type: %v, %v", one, err)
	}
	if ideas, err := ReadEventsOfPrefix(dir, "idea."); err != nil || len(ideas) != 1 {
		t.Fatalf("prefix: %v, %v", ideas, err)
	}
	if some, err := ReadEventsOfKinds(dir, "feature.started", "idea."); err != nil || len(some) != 2 {
		t.Fatalf("kinds: %v, %v", some, err)
	}
	for range 2 {
		if events := mustRead(t, dir); len(events) != 2 {
			t.Fatalf("whole: %v", events)
		}
	}
}

// F-0822 crit. 7: a torn line of another type does not fail a read of one type,
// before or after the read of the whole log failed on it.
func TestKeptEventsTornLineOfAnotherType(t *testing.T) {
	dir, file, _ := wholeRead(t)
	rewrite(t, file, `"type":"idea.captured"`, `"type":"idea.captured" `, time.Second)
	rewrite(t, file, `{`, `x`, 0) // the first line, note.added
	for range 2 {
		if one, err := ReadEventsOfType(dir, "feature.started"); err != nil || len(one) != 1 {
			t.Fatalf("type: %v, %v", one, err)
		}
		if _, err := ReadEvents(dir); err == nil {
			t.Fatal("torn line read without error")
		}
	}
}

// F-0822 crit. 7: another size with the old time, and another name with the
// same size and time, are each a changed log.
func TestKeptEventsStampHoldsSizeAndName(t *testing.T) {
	dir, file, _ := wholeRead(t)
	rewrite(t, file, "note.added", "note.amended", 0)
	if typ := mustRead(t, dir)[0].Type; typ != "note.amended" {
		t.Fatalf("another size, same time: %s", typ)
	}
	rewrite(t, file, "note.amended", "note.renamed", 0)
	if err := os.Rename(file, filepath.Join(filepath.Dir(file), "2026-02.ndjson")); err != nil {
		t.Fatal(err)
	}
	if typ := mustRead(t, dir)[0].Type; typ != "note.renamed" {
		t.Fatalf("another name, same size and time: %s", typ)
	}
}
