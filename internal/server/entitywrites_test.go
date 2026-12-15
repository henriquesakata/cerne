package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0621 crit. 5: the detail of a note, runbook and decision carries its
// writes with the session — and [] (never null) when it has none.
func TestEntityDetailWrites(t *testing.T) {
	repoDir, projDir := newBackend(t)
	now := time.Now().UTC()
	for _, err := range []error{
		store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "n", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}),
		store.SaveRunbook(repoDir, store.Runbook{ID: "RB-0001", Title: "r", State: domain.RunbookActive, CreatedAt: now, UpdatedAt: now}),
		store.SaveDecision(repoDir, store.Decision{ID: "D-0001", Title: "d", State: domain.DecisionActive, CreatedAt: now, UpdatedAt: now}),
		store.AppendEvent(repoDir, domain.NewEvent("N-0001", "note.created", map[string]string{"provider": "openai", "model": "gpt-x", "source": "declared", "session": "sess-1"}, "agent:m")),
		store.AppendEvent(repoDir, domain.NewEvent("RB-0001", "runbook.created", map[string]string{"source": "human"}, "person")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]int{"/api/notes/N-0001": 1, "/api/runbooks/RB-0001": 1, "/api/decisions/D-0001": 0} {
		var got struct {
			Writes []app.DocWrite `json:"writes"`
		}
		rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, path, "", &got)
		if rec.Code != http.StatusOK || got.Writes == nil || len(got.Writes) != want {
			t.Fatalf("%s: status %d writes %#v, want %d (non-nil)", path, rec.Code, got.Writes, want)
		}
	}
	var got struct {
		Writes []app.DocWrite `json:"writes"`
	}
	doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/notes/N-0001", "", &got)
	if w := got.Writes[0]; w.Provider != "openai" || w.Model != "gpt-x" || w.Session != "sess-1" {
		t.Fatalf("write = %+v", w)
	}
}
