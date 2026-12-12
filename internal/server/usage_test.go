package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// uiQueryLog reads the query log beside the clone repoDir.
func uiQueryLog(t *testing.T, repoDir string) []app.QueryRecord {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "querylog.ndjson"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []app.QueryRecord
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var q app.QueryRecord
		if json.Unmarshal([]byte(l), &q) == nil {
			out = append(out, q)
		}
	}
	return out
}

// F-0590 crit. 1: the Search and Ask screens record on the ui channel, as the
// human at the browser; the remote cerne serve records nothing.
func TestSearchAndAskRecordUIQueries(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "agent") // the process env does not name the person at the browser
	seedFeature(t, repoDir, "F-0001", "Boletos recorrentes", domain.StateImplemented)
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Pagamento de boletos mensais no satélite."))
	h := New(repoDir, projDir, "proj-ql")
	var body map[string]any
	if rec := doJSON(t, h, http.MethodGet, "/api/search?q=boletos", "", &body); rec.Code != http.StatusOK {
		t.Fatalf("search: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/ask", `{"query":"zzzz"}`, &body); rec.Code != http.StatusOK {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body.String())
	}
	got := uiQueryLog(t, repoDir)
	if len(got) != 2 {
		t.Fatalf("lines = %+v", got)
	}
	s, a := got[0], got[1]
	if s.Command != "search" || s.Channel != "ui" || s.Actor != "human" || s.Query != "boletos" || s.Results != 1 || strings.Join(s.Top, ",") != "F-0001" {
		t.Fatalf("search line = %+v", s)
	}
	if a.Command != "ask" || a.Channel != "ui" || a.Actor != "human" || a.Query != "zzzz" || a.Results != 0 {
		t.Fatalf("ask line = %+v", a)
	}

	remote := markRemote(func(w http.ResponseWriter, r *http.Request) { handleSearch(w, r, repoDir, "proj-ql") })
	rec := httptest.NewRecorder()
	remote(rec, localRequest(http.MethodGet, "/api/search?q=boletos", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("remote search: %d", rec.Code)
	}
	if got := uiQueryLog(t, repoDir); len(got) != 2 {
		t.Fatalf("the remote serve recorded: %+v", got)
	}
}
