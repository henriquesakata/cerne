package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0571 crit. 8 (server): POST /ideas/{id}/note creates the note the CLI's
// --from-idea would, and refuses with the idea's own errors.
func TestIdeaNoteRoute(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	if _, err := app.CreateIdea(repoDir, projDir, "Pegadinha do cache", "expira em 5 min", []string{"infra"}, []string{"gitea"}, "", false); err != nil {
		t.Fatal(err)
	}
	h := New(repoDir, projDir, "")
	var got struct {
		Idea store.Idea `json:"idea"`
		Note store.Note `json:"note"`
	}
	rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/note", `{}`, &got)
	if rec.Code != http.StatusOK || got.Note.ID != "N-0001" || got.Note.Title != "Pegadinha do cache" || got.Idea.State != "resolved" {
		t.Fatalf("note = %d %s", rec.Code, rec.Body.String())
	}
	var e map[string]any
	rec = doJSON(t, h, http.MethodPost, "/api/ideas/I-0001/note", `{}`, &e)
	if body := rec.Body.String(); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "resolved") {
		t.Fatalf("second = %d %s, want 422 naming resolved", rec.Code, body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/ideas/I-0099/note", `{}`, &e); rec.Code != http.StatusNotFound {
		t.Fatalf("missing idea = %d, want 404", rec.Code)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 1 {
		t.Fatalf("notes = %d, want 1", len(notes))
	}
}
