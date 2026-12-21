package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// F-0692 crit. 1, 6
func TestRecordNoteUseWritesOnlyIDSessionChannelInstant(t *testing.T) {
	c := t.TempDir()
	RecordNoteUse(c, "N-0001", "s1", ndT0)
	raw, err := os.ReadFile(filepath.Join(c, "notedelivery.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(raw), &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"ts": "2026-12-05T10:00:00Z", "note": "N-0001", "channel": "use", "session": "s1"}
	if len(m) != len(want) {
		t.Fatalf("line = %v, want exactly %v", m, want)
	}
	for k, v := range want {
		if m[k] != v {
			t.Fatalf("%s = %v, want %v", k, m[k], v)
		}
	}
}

// F-0692 crit. 6
func TestNoteUseLineIsNotADelivery(t *testing.T) {
	c := t.TempDir()
	RecordNoteUse(c, "N-0001", "s1", ndT0)
	if got := NoteDeliveries(c)["N-0001"]; got.Count != 0 || got.ByChannel["use"] != 0 {
		t.Fatalf("use counted as delivery: %+v", got)
	}
	if !NoteDeliveriesSince(c).IsZero() {
		t.Fatal("a use line must not start the delivery log")
	}
}

// F-0692 crit. 2
func TestNoteUseCountsForTheSessionsLatestDelivery(t *testing.T) {
	c := t.TempDir()
	RecordNoteDeliveries(c, ndT0, DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	RecordNoteDeliveries(c, ndT0.Add(time.Minute), DeliveryBash, "git tag", "s1", []string{"N-0001"})
	RecordNoteDeliveries(c, ndT0.Add(time.Minute), DeliveryReminder, "", "s2", []string{"N-0001"})
	RecordNoteUse(c, "N-0001", "s1", ndT0.Add(2*time.Minute))
	RecordNoteUse(c, "N-0001", "s3", ndT0.Add(3*time.Minute)) // never received it
	RecordNoteUse(c, "N-0002", "s1", ndT0.Add(3*time.Minute)) // no delivery at all
	got := NoteDeliveries(c)
	s := got["N-0001"]
	if s.Count != 3 || s.Used != 1 || s.UsedByChannel[DeliveryBash] != 1 || s.UsedByChannel[DeliveryEdit] != 0 || s.Spontaneous != 1 {
		t.Fatalf("N-0001 = %+v", s)
	}
	if o := got["N-0002"]; o.Count != 0 || o.Spontaneous != 1 || o.Used != 0 {
		t.Fatalf("N-0002 = %+v", o)
	}
}

// F-0692 crit. 2
func TestNoteUseBeforeDeliveryIsSpontaneous(t *testing.T) {
	c := t.TempDir()
	RecordNoteUse(c, "N-0001", "s1", ndT0)
	RecordNoteDeliveries(c, ndT0.Add(time.Minute), DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	if s := NoteDeliveries(c)["N-0001"]; s.Used != 0 || s.Spontaneous != 1 || s.Count != 1 {
		t.Fatalf("%+v", s)
	}
}

// F-0692 crit. 2, 4
func TestNoteUseSinceIsTheFirstUseLine(t *testing.T) {
	c := t.TempDir()
	RecordNoteDeliveries(c, ndT0, DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	if !NoteUseSince(c).IsZero() {
		t.Fatal("an old log without use lines has no measure start")
	}
	if s := NoteDeliveries(c)["N-0001"]; s.Used != 0 || s.Spontaneous != 0 || s.Count != 1 {
		t.Fatalf("%+v", s)
	}
	RecordNoteUse(c, "N-0001", "s1", ndT0.Add(time.Hour))
	if got := NoteUseSince(c); !got.Equal(ndT0.Add(time.Hour)) {
		t.Fatalf("since = %v", got)
	}
}

// F-0692 crit. 6
func TestRecentNoteDeliveriesSkipsUseLines(t *testing.T) {
	c := t.TempDir()
	RecordNoteDeliveries(c, ndT0, DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	RecordNoteUse(c, "N-0001", "s1", ndT0.Add(time.Minute))
	if got := RecentNoteDeliveries(c, "N-0001", nil); len(got) != 1 || got[0].Channel != DeliveryEdit {
		t.Fatalf("recent = %+v", got)
	}
}
