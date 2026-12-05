package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0574 crit. 6 (server half): POST /api/notes/merge creates the note and
// supersedes the old ones (200 with the new note); a refusal is an error
// status with its message and writes nothing.
func TestNoteMergeRoute(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Gate remoto exige procuração", State: domain.NoteActive, Components: []string{"gates"}},
		{ID: "N-0002", Title: "Cache de índice reconstruído", State: domain.NoteActive, Components: []string{"index"}},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	h := New(repoDir, projDir, "")

	var e struct {
		Error string `json:"error"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/merge", `{"ids":["N-0001","N-0009"],"body":"c","reason":"r"}`, &e); rec.Code < 400 || !strings.Contains(e.Error, "N-0009") {
		t.Fatalf("missing note = %d %s", rec.Code, rec.Body)
	}
	if _, err := store.LoadNote(repoDir, "N-0003"); err == nil {
		t.Fatal("a refusal wrote a note")
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/merge", `not json`, &e); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d", rec.Code)
	}

	var ok struct {
		Note store.Note `json:"note"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/merge", `{"ids":["N-0001","N-0002"],"title":"Gate e índice","body":"Corpo.","reason":"mesmo assunto"}`, &ok); rec.Code != http.StatusOK {
		t.Fatalf("merge = %d %s", rec.Code, rec.Body)
	}
	if ok.Note.ID != "N-0003" || len(ok.Note.Components) != 2 {
		t.Fatalf("note = %+v", ok.Note)
	}
	if old, _ := store.LoadNote(repoDir, "N-0001"); old.State != domain.NoteSuperseded || old.SupersededBy != "N-0003" {
		t.Fatalf("old = %+v", old)
	}
}
