package app

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The assembly must put each date in its own field: errata.added → Errata,
// Review.At → Reviewed, a decision's ReviewedAt and Review → the newest.
func TestCitedEntitiesAssembly(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC) }
	dp := func(d int) *time.Time { t := day(d); return &t }
	body := func(string) (string, bool) { return "see `a/b.go`", true }
	gone := func(string) (string, bool) { return "", false }
	errata := map[string]time.Time{"N-1": day(5), "D-1": day(6)}
	notes := []store.Note{
		{ID: "N-1", State: domain.NoteActive, CreatedAt: day(1), Review: &store.Review{At: day(3)}},
		{ID: "N-2", State: domain.NoteSuperseded, CreatedAt: day(1)},
	}
	decisions := []store.Decision{
		{ID: "D-1", State: domain.DecisionActive, CreatedAt: day(2), ReviewedAt: dp(8), Review: &store.Review{At: day(9)}},
		{ID: "D-2", State: domain.DecisionActive, CreatedAt: day(2), ReviewedAt: dp(8)},
	}
	got := citedEntities(notes, decisions, errata, body, func(id string) (string, bool) {
		if id == "D-2" {
			return gone(id)
		}
		return body(id)
	})
	if len(got) != 2 {
		t.Fatalf("got %+v, want N-1 and D-1 only (superseded and unreadable are out)", got)
	}
	n, d := got[0], got[1]
	if n.ID != "N-1" || n.Kind != "note" || !n.Created.Equal(day(1)) || !n.Errata.Equal(day(5)) || !n.Reviewed.Equal(day(3)) {
		t.Errorf("note = %+v", n)
	}
	if d.ID != "D-1" || d.Kind != "decision" || !d.Created.Equal(day(2)) || !d.Errata.Equal(day(6)) || !d.Reviewed.Equal(day(9)) {
		t.Errorf("decision = %+v", d)
	}
}
