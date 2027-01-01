package app

import (
	"reflect"
	"testing"
)

// rowDeliver logs a delivery of one note with its row and score.
func rowDeliver(cache string, min int, channel, note string, line int, score float64) {
	target := "F-0001"
	if channel != DeliveryContext {
		target = ""
	}
	RecordRowDeliveries(cache, ccAt(min), channel, target, "s1", []string{note},
		map[string]string{note: "link"}, map[string]NoteRow{note: {line, score}}, false)
}

// F-0819 crit. 10: a note that arrived carries the row of its first delivery
// and the highest score of row 9; a note row 8 held and nothing brought is in
// held, once, never in shown, and says whether the card opened it.
func TestCardUsageCarriesRowsAndHeldNotes(t *testing.T) {
	cache, repo := feedbackFixture(t)
	rowDeliver(cache, 11, DeliveryContext, "N-0001", 9, 3.75)
	rowDeliver(cache, 12, DeliveryReminder, "N-0001", 9, 4.254)
	rowDeliver(cache, 13, DeliveryContext, "N-0001", 2, 0) // cited since: the first delivery decided
	rowDeliver(cache, 11, DeliveryContext, "N-0002", 2, 0)
	rowDeliver(cache, 12, DeliveryContext, "N-0002", 9, 4)
	deliver(cache, 11, DeliveryEdit, "a.go", "s1", "", "N-0003") // a hook: no row
	for i, score := range []float64{3.0, 3.5, 3.25} {            // one line per edit or prompt that met it
		RecordHeldNotes(cache, ccAt(14+i), "F-0001", "s1", []HeldNote{
			{ID: "N-0004", Line: 8, Score: score},
			{ID: "N-0005", Line: 8, Score: 2.25},
			{ID: "N-0001", Line: 8, Score: 3}, // it arrived by another way
			{ID: "N-0006", Line: 6},           // not row 8
		})
	}
	read(cache, 19, "s1", "N-0004")

	got := usageOf(t, cache, repo, t.TempDir(), "F-0001")
	rows := map[string]NoteRow{}
	for _, n := range got.Shown {
		rows[n.ID] = n.NoteRow
	}
	if want := map[string]NoteRow{"N-0001": {9, 4.25}, "N-0002": {Line: 2}, "N-0003": {}}; !reflect.DeepEqual(rows, want) {
		t.Errorf("shown rows = %+v, want %+v", rows, want)
	}
	if want := []HeldCardNote{{ID: "N-0004", Score: 3.5, Opened: true}, {ID: "N-0005", Score: 2.25}}; !reflect.DeepEqual(got.Held, want) {
		t.Errorf("held = %+v, want %+v", got.Held, want)
	}
}
