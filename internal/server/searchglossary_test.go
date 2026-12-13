package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0603 crit. 2: the Search screen goes through the same swap as cerne
// search: the note found by the glossary term, and the swap in swaps.
func TestSearchEndpointGlossarySwap(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Fuso horário", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"timezone"}},
		{ID: "N-0002", Title: "Fuso horário dos relatórios", State: domain.NoteActive},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repoDir, "content", "notes", n.ID+".md"), []byte("# "+n.Title+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		Results []struct {
			EntityID string `json:"entity_id"`
		} `json:"results"`
		Swaps []struct{ From, To, Note string } `json:"swaps"`
	}
	rec := doJSON(t, New(repoDir, projDir, "proj-search"), http.MethodGet, "/api/search?q=timezone", "", &got)
	if rec.Code != http.StatusOK || len(got.Swaps) != 1 || got.Swaps[0].Note != "N-0001" || got.Swaps[0].To != "Fuso horário" {
		t.Fatalf("code=%d swaps=%+v: %s", rec.Code, got.Swaps, rec.Body.String())
	}
	found := false
	for _, r := range got.Results {
		found = found || r.EntityID == "N-0002"
	}
	if !found {
		t.Fatalf("N-0002 not found through the swap: %s", rec.Body.String())
	}
}
