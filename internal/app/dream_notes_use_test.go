package app

import (
	"testing"
	"time"
)

// F-0692 crit. 6: a use line is not a delivery, also for the notes the dream
// summary says were given to each session.
func TestDeliveredBySessionSkipsUseLines(t *testing.T) {
	c := t.TempDir()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	RecordNoteDeliveries(c, t0, DeliveryEdit, "a.go", "s1", []string{"N-0001"})
	RecordNoteUse(c, "N-0001", "s1", t0.Add(time.Minute))
	RecordNoteUse(c, "N-0002", "s1", t0.Add(2*time.Minute)) // a spontaneous read
	got := deliveredBySession(c, t0.Add(-time.Hour))["s1"]
	if len(got) != 1 || got[0] != "N-0001" {
		t.Fatalf("given to s1 = %v, want only N-0001", got)
	}
}
