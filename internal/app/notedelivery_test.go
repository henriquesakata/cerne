package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
