package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0577 crit. 3, crit. 5: the note detail carries the count by channel and the
// recent deliveries (a bash target is the trigger, not the line); the project
// snapshot keeps deliveries and last_delivery and carries no recent list.
func TestNoteDetail_DeliveriesByChannel(t *testing.T) {
	repoDir, projDir := newBackend(t)
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "n", State: domain.NoteActive, When: []string{"bash:go test"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cache := filepath.Dir(repoDir)
	app.RecordNoteDeliveries(cache, at, app.DeliveryEdit, "a.go", "s", []string{"N-0001"})
	app.RecordNoteDeliveries(cache, at.Add(time.Hour), app.DeliveryBash, `go test ./... token abc123`, "s", []string{"N-0001"})
	h := New(repoDir, projDir, "")
	var got struct {
		ByChannel map[string]int `json:"by_channel"`
		Recent    []struct {
			Channel string `json:"channel"`
			Target  string `json:"target"`
		} `json:"recent_deliveries"`
	}
	rec := doJSON(t, h, http.MethodGet, "/api/notes/N-0001", "", &got)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got.ByChannel["edit"] != 1 || got.ByChannel["bash"] != 1 || len(got.Recent) != 2 ||
		got.Recent[0].Channel != "bash" || got.Recent[0].Target != "go test" || strings.Contains(rec.Body.String(), "abc123") {
		t.Fatalf("detail = %+v\n%s", got, rec.Body.String())
	}
	var snap map[string]any
	rec = doJSON(t, h, http.MethodGet, "/api/state", "", &snap)
	if strings.Contains(rec.Body.String(), "recent_deliveries") || !strings.Contains(rec.Body.String(), `"last_delivery"`) {
		t.Fatalf("snapshot: %s", rec.Body.String())
	}
}
