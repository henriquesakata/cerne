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

// F-0720 crit. 9: /api/search carries the group in force, always present, and
// keeps results as they were.
func TestSearchEndpointCurrent(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	seedFeature(t, repoDir, "F-0001", "Boletos recorrentes", domain.StateImplemented)
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Pagamento de boletos mensais."))
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "Boletos vencem em 3 dias", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(repoDir, "content", "notes", "N-0001.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("Boletos vencem em 3 dias."), 0o644); err != nil {
		t.Fatal(err)
	}
	h := New(repoDir, projDir, "proj-search")
	var got searchResponse
	if rec := doJSON(t, h, http.MethodGet, "/api/search?q=boletos", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("search: %d %s", rec.Code, rec.Body.String())
	}
	if len(got.Current) != 1 || got.Current[0].EntityID != "N-0001" || got.Current[0].Snippet == "" {
		t.Fatalf("current = %+v", got.Current)
	}
	if len(got.Results) != 2 {
		t.Fatalf("results = %+v, want the note and the card, as before", got.Results)
	}
	rec := doJSON(t, h, http.MethodGet, "/api/search?q=zzzz", "", &got)
	if got.Current == nil || len(got.Current) != 0 {
		t.Fatalf("current must be [] when empty: %s", rec.Body.String())
	}
}
