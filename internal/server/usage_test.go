package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// F-0590 crit. 3: GET /api/usage?days=N answers the report for N in 1..365,
// 7 by default, and refuses anything else.
func TestUsageEndpoint(t *testing.T) {
	repoDir, projDir := newBackend(t)
	app.RecordQuery(filepath.Dir(repoDir), time.Now(), "search", "mcp", "agent", "deploy", 0, nil)
	h := New(repoDir, projDir, "proj-usage")
	var got app.UsageReport
	if rec := doJSON(t, h, http.MethodGet, "/api/usage", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if got.Days != 7 || got.Queries.Total != 1 || got.Knowledge.Created == nil {
		t.Fatalf("report = %+v", got)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/usage?days=30", "", &got); rec.Code != http.StatusOK || got.Days != 30 {
		t.Fatalf("days=30: %d %+v", rec.Code, got)
	}
	for _, bad := range []string{"0", "366", "abc"} {
		var e map[string]any
		if rec := doJSON(t, h, http.MethodGet, "/api/usage?days="+bad, "", &e); rec.Code != http.StatusBadRequest {
			t.Fatalf("days=%s: status %d", bad, rec.Code)
		}
	}
}

// F-0590 crit. 13: GET /api/usage/recent is the newest twenty, newest first.
func TestUsageRecentEndpoint(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t0 := time.Now().Add(-time.Hour)
	for i := 0; i < 22; i++ {
		app.RecordQuery(filepath.Dir(repoDir), t0.Add(time.Duration(i)*time.Second), "ask", "cli", "agent", "q", i, nil)
	}
	var got []app.QueryRecord
	if rec := doJSON(t, New(repoDir, projDir, "proj-usage"), http.MethodGet, "/api/usage/recent", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(got) != 20 || got[0].Results != 21 || got[19].Results != 2 {
		t.Fatalf("recent = %+v", got)
	}
}

// F-0590 crit. 2: the usage routes read this machine's logs; the remote
// cerne serve does not expose them.
func TestUsageRoutesAreLocalOnly(t *testing.T) {
	seen := 0
	for _, rt := range dataRoutes() {
		if rt.pattern == "/usage" || rt.pattern == "/usage/recent" {
			seen++
			if rt.remote {
				t.Fatalf("%s is remote", rt.pattern)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("usage routes = %d, want 2", seen)
	}
}
