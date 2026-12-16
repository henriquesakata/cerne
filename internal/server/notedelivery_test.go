package server

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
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

// F-0573 crit. 4: /api/state lists the notes note-undelivered names, the same
// ones the lint warning lists.
func TestState_UndeliveredNotes(t *testing.T) {
	repoDir, projDir := newBackend(t)
	old := time.Now().AddDate(0, 0, -90)
	for _, id := range []string{"N-0001", "N-0002"} {
		if err := store.SaveNote(repoDir, store.Note{ID: id, Title: id, State: domain.NoteActive, CreatedAt: old}); err != nil {
			t.Fatal(err)
		}
	}
	cache := filepath.Dir(repoDir)
	app.RecordNoteDeliveries(cache, time.Now().AddDate(0, 0, -60), app.DeliveryEdit, "a.go", "", []string{"N-0002"})
	app.RecordNoteDeliveries(cache, time.Now().AddDate(0, 0, -2), app.DeliveryEdit, "a.go", "", []string{"N-0002"})
	var got struct {
		Undelivered []string `json:"undelivered_notes"`
	}
	if rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/state", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if len(got.Undelivered) != 1 || got.Undelivered[0] != "N-0001" {
		t.Fatalf("undelivered_notes = %v", got.Undelivered)
	}
}

// F-0622 crit. 5, 6: /api/state lists the unreviewed notes and the note detail
// says it too; a person's keep clears both.
func TestState_UnreviewedNotes(t *testing.T) {
	repoDir, projDir := newBackend(t)
	for id, byAgent := range map[string]bool{"N-0001": true, "N-0002": false} {
		if err := store.SaveNote(repoDir, store.Note{ID: id, Title: id, State: domain.NoteActive, ByAgent: byAgent, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	h := New(repoDir, projDir, "")
	var st struct {
		Unreviewed []string `json:"unreviewed_notes"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/state", "", &st); rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if len(st.Unreviewed) != 1 || st.Unreviewed[0] != "N-0001" {
		t.Fatalf("unreviewed_notes = %v", st.Unreviewed)
	}
	var d struct {
		Unreviewed bool `json:"unreviewed"`
	}
	doJSON(t, h, http.MethodGet, "/api/notes/N-0001", "", &d)
	if !d.Unreviewed {
		t.Fatal("detail of an agent note must say unreviewed")
	}
	var d2 struct {
		Unreviewed bool `json:"unreviewed"`
	}
	doJSON(t, h, http.MethodGet, "/api/notes/N-0002", "", &d2)
	if d2.Unreviewed {
		t.Fatal("detail of a person's note must not")
	}
}
