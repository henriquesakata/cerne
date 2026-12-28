package app

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0765 crit. 7, 8: in every reader of the delivery log, a base's note is not
// the project's note of the same number.
func TestLinkedDeliveriesStayApart(t *testing.T) {
	cache, at := t.TempDir(), time.Now().Add(-time.Hour)
	RecordNoteUse(cache, "N-0009", "s0", at.Add(-time.Minute))
	RecordPackDeliveries(cache, at, "F-0001", "s1", []string{"plat:N-0001", "N-0001"}, nil)
	RecordPackDeliveries(cache, at, "F-0001", "s2", []string{"plat:N-0001"}, nil)
	RecordNoteUse(cache, "plat:N-0001", "s1", at.Add(time.Minute))

	stats := NoteDeliveries(cache)
	if own, base := stats["N-0001"], stats["plat:N-0001"]; own.Count != 1 || own.Used != 0 || base.Count != 2 || base.Used != 1 {
		t.Errorf("deliveries: own %+v, base %+v", own, base)
	}
	// The stats ranking is of the project's notes, which it titles.
	top, total := deliveredSince(cache, at.Add(-time.Hour), []store.Note{{ID: "N-0001", Title: "Own"}})
	if len(top) != 1 || top[0] != (NoteCount{"N-0001", "Own", 1, 0}) || total.MeasuredDeliveries != 1 || total.MeasuredUsed != 0 {
		t.Errorf("stats: %+v %+v", top, total)
	}
}
