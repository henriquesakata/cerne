package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0550 crit. 14 (server half): PUT /api/notes/{id}/forbid saves the list
// (200), refuses each bad request with its message (400), answers 404 for an
// unknown note, and GET /api/notes/{id} carries forbid.
func TestNoteForbidRoute(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Cobrança", State: domain.NoteActive, Components: []string{"glossary"}},
		{ID: "N-0002", Title: "Fatura", State: domain.NoteActive, Components: []string{"glossary"}},
		{ID: "N-0003", Title: "Plain", State: domain.NoteActive, Components: []string{"x"}},
		{ID: "N-0004", Title: "Old", State: domain.NoteSuperseded, Components: []string{"glossary"}},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	h := New(repoDir, projDir, "")

	var saved struct {
		Note store.Note `json:"note"`
	}
	if rec := doJSON(t, h, http.MethodPut, "/api/notes/N-0001/forbid", `{"forbid":[" boleto ","Boleto","duplicata"]}`, &saved); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(saved.Note.Forbid, []string{"boleto", "duplicata"}) {
		t.Fatalf("saved = %v", saved.Note.Forbid)
	}
	var detail struct {
		Note store.Note `json:"note"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/notes/N-0001", "", &detail); rec.Code != http.StatusOK || !slices.Equal(detail.Note.Forbid, []string{"boleto", "duplicata"}) {
		t.Fatalf("GET = %d, forbid %v", rec.Code, detail.Note.Forbid)
	}

	for _, c := range []struct{ id, body, want string }{
		{"N-0001", `{"forbid":["pix"]}`, "too short"},
		{"N-0001", `{"forbid":["cobrança"]}`, "the term itself"},
		{"N-0001", `{"forbid":["fatura"]}`, "N-0002"},
		{"N-0003", `{"forbid":["boleto"]}`, "glossary"},
		{"N-0004", `{"forbid":["boleto"]}`, "not active"},
		{"N-0001", `not json`, "invalid request body"},
	} {
		var e struct {
			Error string `json:"error"`
		}
		rec := doJSON(t, h, http.MethodPut, "/api/notes/"+c.id+"/forbid", c.body, &e)
		if rec.Code != http.StatusBadRequest || !strings.Contains(e.Error, c.want) {
			t.Fatalf("PUT %s %s = %d %q, want 400 with %q", c.id, c.body, rec.Code, e.Error, c.want)
		}
	}
	var e struct {
		Error string `json:"error"`
	}
	if rec := doJSON(t, h, http.MethodPut, "/api/notes/N-9999/forbid", `{"forbid":[]}`, &e); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown note = %d", rec.Code)
	}
}
