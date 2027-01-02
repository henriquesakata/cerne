package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestWorkEndpoint: GET /api/work returns every work regardless of state —
// the UI filters active vs terminated, not the server.
func TestWorkEndpoint(t *testing.T) {
	repoDir, projDir := newBackend(t)
	now := time.Now().UTC()
	for _, w := range []store.Work{
		{ID: "W-0001", Title: "Investigar erro X", State: domain.WorkActive, Actor: "a@b", CreatedAt: now, UpdatedAt: now},
		{ID: "W-0002", Title: "Já terminou", State: domain.WorkDone, Actor: "a@b", Note: "ok", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatalf("SaveWork %s: %v", w.ID, err)
		}
	}

	h := New(repoDir, projDir, "proj")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(http.MethodGet, "/api/work", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var payload workResponse
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Works) != 2 {
		t.Fatalf("works = %d, want 2 (every state, UI filters)", len(payload.Works))
	}
	ids := map[string]bool{}
	for _, w := range payload.Works {
		ids[w.ID] = true
	}
	if !ids["W-0001"] || !ids["W-0002"] {
		t.Fatalf("works = %+v, want both W-0001 and W-0002", payload.Works)
	}
}

func TestWorkEndpointEmptyBackend(t *testing.T) {
	repoDir, projDir := newBackend(t)

	h := New(repoDir, projDir, "proj")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(http.MethodGet, "/api/work", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var payload workResponse
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Works) != 0 {
		t.Fatalf("works = %+v, want empty", payload.Works)
	}
}

// F-0835 crit. 11: the active works answer in a key apart, and works keeps its
// shape; the session signal comes from this machine's bindings.
func TestWorkEndpointActivity(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "repo") // the bindings live beside the clone
	if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	seedFeature(t, repoDir, "F-0001", "Feature A", domain.StateInDevelopment)
	now := time.Now().UTC()
	for _, w := range []store.Work{
		{ID: "W-0001", Title: "Fila", Goal: "Alvo", State: domain.WorkActive, Refs: []string{"F-0001"}, CreatedAt: now, UpdatedAt: now},
		{ID: "W-0002", Title: "Fim", State: domain.WorkDone, CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess", "W-0001"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New(repoDir, t.TempDir(), "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/work", nil))
	var got struct {
		Works    []map[string]any            `json:"works"`
		Activity map[string]app.WorkActivity `json:"activity"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Works) != 2 || got.Works[0]["goal"] != "Alvo" || got.Works[0]["last_signal"] != nil {
		t.Fatalf("works = %+v", got.Works)
	}
	if a := got.Activity["W-0001"]; len(got.Activity) != 1 || len(a.Cards) != 1 || a.Cards[0].Title != "Feature A" || !a.Working {
		t.Fatalf("activity = %+v", got.Activity)
	}
}
