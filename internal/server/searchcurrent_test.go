package server

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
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
	// F-0742 crit. 4, 12: the API says when nothing in force answers.
	if got.NothingInForce {
		t.Fatal("nothing_in_force with a group")
	}
	// F-0750 crit. 9: and when what is in force barely touches the question.
	if got.WeakInForce {
		t.Fatal("weak_in_force with a group that covers the query")
	}
	if doJSON(t, h, http.MethodGet, "/api/search?q=pagamento+vencem+boletos", "", &got); !got.WeakInForce || len(got.Current) != 1 {
		t.Fatalf("want weak_in_force: %+v", got)
	}
	rec := doJSON(t, h, http.MethodGet, "/api/search?q=zzzz", "", &got)
	if !got.NothingInForce || !strings.Contains(rec.Body.String(), `"nothing_in_force": true`) {
		t.Fatalf("want nothing_in_force: %s", rec.Body.String())
	}
	if got.Current == nil || len(got.Current) != 0 {
		t.Fatalf("current must be [] when empty: %s", rec.Body.String())
	}
}

// F-0720 crit. 9, 10: the query log counts what the screen showed, the group
// included: a word only the group matched did not find nothing.
func TestSearchEndpointLogsGroup(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	now := time.Now().UTC()
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "Valor estornado", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(repoDir, "content", "notes", "N-0001.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("O valor estornado volta em 3 dias."), 0o644); err != nil {
		t.Fatal(err)
	}
	var got searchResponse
	doJSON(t, New(repoDir, projDir, "proj-search"), http.MethodGet, "/api/search?q=estornar", "", &got)
	if len(got.Current) != 1 || len(got.Results) != 0 {
		t.Fatalf("fixture: current %+v, results %+v", got.Current, got.Results)
	}
	log := app.RecentQueries(filepath.Dir(repoDir), 1)
	if len(log) != 1 || log[0].Results != 1 || !slices.Equal(log[0].Current, []string{"N-0001"}) {
		t.Fatalf("log = %+v", log)
	}
}
