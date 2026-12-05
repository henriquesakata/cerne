package server

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0572 crit. 5: /api/state carries each delivered note's count and last
// delivery, so the Notes tab can show and sort by them.
func TestState_NoteDeliveries(t *testing.T) {
	repoDir, projDir := newBackend(t)
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cache := filepath.Dir(repoDir)
	app.RecordNoteDeliveries(cache, at, app.DeliveryEdit, "a.go", "s", []string{"N-0001"})
	app.RecordNoteDeliveries(cache, at.Add(time.Hour), app.DeliveryBash, "go test", "s", []string{"N-0001"})
	var got struct {
		NoteDeliveries map[string]struct {
			Deliveries   int       `json:"deliveries"`
			LastDelivery time.Time `json:"last_delivery"`
		} `json:"note_deliveries"`
	}
	if rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/state", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	d := got.NoteDeliveries["N-0001"]
	if d.Deliveries != 2 || !d.LastDelivery.Equal(at.Add(time.Hour)) {
		t.Fatalf("note_deliveries = %+v", got.NoteDeliveries)
	}
}
