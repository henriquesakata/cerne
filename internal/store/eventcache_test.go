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

// keptLog is an event log of one file, read once with keeping on. locks is the
// lock count the store asks for.
func keptLog(t *testing.T) (dir, file string, locks *uint64) {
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
	dir, file, locks := keptLog(t)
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
	dir, _, _ := keptLog(t)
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
	dir, file, _ := keptLog(t)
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
	dir, file, _ := keptLog(t)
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
