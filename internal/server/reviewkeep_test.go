package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0578 crit. 3 (server half): POST /api/{notes,runbooks,decisions}/{id}/keep
// stamps the review and answers it, the detail payloads carry it, a missing id
// is 404 and a retired one 400.
func TestKeepRoutesStampAndDetailCarriesReview(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "n", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0002", Title: "old", State: domain.NoteSuperseded, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRunbook(repoDir, store.Runbook{ID: "RB-0001", Title: "r", State: domain.RunbookActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDecision(repoDir, store.Decision{ID: "D-0001", Title: "d", State: domain.DecisionActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	h := New(repoDir, projDir, "")

	type review struct {
		Review *store.Review `json:"review"`
	}
	// the payloads mix objects and strings: read only the kind's own object
	pick := func(raw map[string]json.RawMessage, key string) review {
		var r review
		_ = json.Unmarshal(raw[key], &r)
		return r
	}
	for _, c := range []struct{ path, key string }{
		{"notes/N-0001", "note"}, {"runbooks/RB-0001", "runbook"}, {"decisions/D-0001", "decision"},
	} {
		var before map[string]json.RawMessage
		if rec := doJSON(t, h, http.MethodGet, "/api/"+c.path, "", &before); rec.Code != http.StatusOK || pick(before, c.key).Review != nil {
			t.Fatalf("GET %s = %d review %+v, want none yet", c.path, rec.Code, pick(before, c.key).Review)
		}
		var kept map[string]json.RawMessage
		if rec := doJSON(t, h, http.MethodPost, "/api/"+c.path+"/keep", "", &kept); rec.Code != http.StatusOK || pick(kept, c.key).Review == nil || pick(kept, c.key).Review.ContentHash == "" {
			t.Fatalf("POST keep %s = %d %+v", c.path, rec.Code, pick(kept, c.key))
		}
		var after map[string]json.RawMessage
		doJSON(t, h, http.MethodGet, "/api/"+c.path, "", &after)
		if pick(after, c.key).Review == nil || !pick(after, c.key).Review.At.Equal(pick(kept, c.key).Review.At) {
			t.Fatalf("GET %s after keep = %+v, want the stamp", c.path, pick(after, c.key).Review)
		}
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/N-9999/keep", "", &struct{}{}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown note = %d, want 404", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/N-0002/keep", "", &struct{}{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("superseded note = %d, want 400", rec.Code)
	}
}
