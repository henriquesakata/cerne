package app

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// B-0110: the log is private to the user, new or already created 0644.
func TestNoteDeliveryFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "notedelivery.ndjson")
	RecordNoteDeliveries(dir, time.Now(), DeliveryEdit, "a", "s", []string{"N-0001"})
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("new file: %v %v", fi, err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	RecordNoteDeliveries(dir, time.Now(), DeliveryEdit, "a", "s", []string{"N-0001"})
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("old file mode = %v, want 0600", fi.Mode().Perm())
	}
}

// B-0110: a torn last line must not swallow the next delivery.
func TestNoteDeliveryTornLineKeepsNextDelivery(t *testing.T) {
	dir := t.TempDir()
	torn := `{"ts":"2026-12-01T00:00:00Z","note":"N-0001"`
	if err := os.WriteFile(filepath.Join(dir, "notedelivery.ndjson"), []byte(torn), 0o600); err != nil {
		t.Fatal(err)
	}
	RecordNoteDeliveries(dir, time.Now(), DeliveryEdit, "a", "s", []string{"N-0002"})
	if got := NoteDeliveries(dir)["N-0002"].Count; got != 1 {
		t.Fatalf("N-0002 deliveries = %d, want 1", got)
	}
}

var ndT0 = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

// F-0572 crit. 1
func TestNoteDeliveryRecordsOneLinePerNote(t *testing.T) {
	c := t.TempDir()
	RecordNoteDeliveries(c, ndT0, DeliveryEdit, "a.go", "s1", []string{"N-0001", "N-0002"})
	RecordNoteDeliveries(c, ndT0.Add(time.Hour), DeliveryReminder, "", "", []string{"N-0001"})
	raw, err := os.ReadFile(filepath.Join(c, "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"ts":"2026-12-05T10:00:00Z","note":"N-0001","channel":"edit","target":"a.go","session":"s1"}` + "\n"
	if got := string(raw); len(got) < len(want) || got[:len(want)] != want {
		t.Fatalf("first line = %q", got)
	}
	got := NoteDeliveries(c)
	if got["N-0001"].Count != 2 || got["N-0002"].Count != 1 {
		t.Fatalf("counts = %+v", got)
	}
}

// F-0573 crit. 2
func TestNoteDeliveriesSince(t *testing.T) {
	c := t.TempDir()
	if got := NoteDeliveriesSince(c); !got.IsZero() {
		t.Fatalf("missing log: %v", got)
	}
	if err := os.WriteFile(filepath.Join(c, "notedelivery.ndjson"), []byte("{torn\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := NoteDeliveriesSince(c); !got.IsZero() {
		t.Fatalf("only a torn line: %v", got)
	}
	RecordNoteDeliveries(c, ndT0, DeliveryEdit, "a.go", "", []string{"N-0001"})
	RecordNoteDeliveries(c, ndT0.Add(time.Hour), DeliveryEdit, "a.go", "", []string{"N-0002"})
	if got := NoteDeliveriesSince(c); !got.Equal(ndT0) {
		t.Fatalf("since = %v, want %v", got, ndT0)
	}
}

// F-0572 crit. 2
func TestNoteDeliveryWriteFailureIsSilent(t *testing.T) {
	c := t.TempDir()
	if err := os.Mkdir(filepath.Join(c, "notedelivery.ndjson"), 0o755); err != nil { // a directory where the file goes
		t.Fatal(err)
	}
	RecordNoteDeliveries(c, ndT0, DeliveryBash, "go test", "s", []string{"N-0001"}) // must not panic
	RecordNoteDeliveries(filepath.Join(c, "missing", "deep"), ndT0, DeliveryBash, "", "", []string{"N-1"})
	if len(NoteDeliveries(c)) != 0 {
		t.Fatal("unreadable log must read as empty")
	}
}

// F-0572 crit. 1, 6
func TestNoteDeliveryAggregateSkipsBadLinesAndKeepsNotesApart(t *testing.T) {
	c := t.TempDir()
	RecordNoteDeliveries(c, ndT0, DeliveryContext, "F-1", "", []string{"N-0001"}) // later superseded by N-0002
	RecordNoteDeliveries(c, ndT0.Add(time.Hour), DeliveryContext, "F-1", "", []string{"N-0002"})
	f, _ := os.OpenFile(filepath.Join(c, "notedelivery.ndjson"), os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("{torn\n")
	f.Close()
	got := NoteDeliveries(c)
	if got["N-0001"].Count != 1 || got["N-0002"].Count != 1 || !got["N-0001"].Last.Equal(ndT0) || !got["N-0002"].Last.Equal(ndT0.Add(time.Hour)) {
		t.Fatalf("got %+v", got)
	}
}

// F-0700 crit. 3: the log line carries the context of the delivery; an old
// line without it stays out of the measure.
func TestNoteDeliveryRecordsContextAndMeasuresPerPair(t *testing.T) {
	c := t.TempDir()
	RecordContextDeliveries(c, ndT0, DeliveryContext, "F-1", "s1", []string{"N-0001", "N-0002"}, map[string]string{"N-0001": "link", "N-0002": "component:cli"})
	RecordNoteUse(c, "N-0001", "s1", ndT0.Add(time.Minute))
	RecordNoteDeliveries(c, ndT0, DeliveryEdit, "a.go", "s2", []string{"N-0001"}) // old line: no context
	raw, _ := os.ReadFile(filepath.Join(c, "notedelivery.ndjson"))
	if !strings.Contains(string(raw), `"context":"component:cli"`) {
		t.Fatalf("no context in the log:\n%s", raw)
	}
	got := NoteUseByContext(c)
	if got[NoteContext{"N-0001", "link"}] != (ContextUse{Used: 1, Delivered: 1}) || got[NoteContext{"N-0002", "component:cli"}] != (ContextUse{Delivered: 1}) || len(got) != 2 {
		t.Fatalf("measure = %+v", got)
	}
}

// F-0700 crit. 4: rate > 0 over >= 3 deliveries first, highest rate first; the
// rest in input order; 2 of 2 does not rise.
func TestOrderByUseFloorAndStability(t *testing.T) {
	ids := []string{"A", "B", "C", "D", "E"}
	use := map[NoteContext]ContextUse{
		{"B", "link"}: {Used: 1, Delivered: 4}, // 0.25
		{"C", "link"}: {Used: 2, Delivered: 3}, // 0.67
		{"D", "link"}: {Used: 2, Delivered: 2}, // under the floor
		{"E", "link"}: {Used: 0, Delivered: 9}, // rate zero
	}
	got := OrderByUse(ids, func(id string) NoteContext { return NoteContext{id, "link"} }, use)
	if want := []string{"C", "B", "A", "D", "E"}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if !slices.Equal(ids, []string{"A", "B", "C", "D", "E"}) {
		t.Fatal("input mutated")
	}
}
