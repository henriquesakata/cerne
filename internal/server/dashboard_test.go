package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

func dashboardBackend(t *testing.T) string {
	t.Helper()
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
		t.Fatalf("InitLayout: %v", err)
	}
	return repoDir
}

// F-0708 crit. 2, 18
func TestDashboardRoute(t *testing.T) {
	h := New(dashboardBackend(t), t.TempDir(), "proj")
	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, localRequest(http.MethodGet, "/api/dashboard"+query, nil))
		return rec
	}
	for query, days := range map[string]int{"": 28, "?days=7": 7, "?days=28": 28, "?days=90": 90} {
		rec := get(query)
		var rep app.DashboardReport
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rep) != nil || rep.Days != days || rep.Cards == nil {
			t.Errorf("GET %q = %d %s", query, rec.Code, rec.Body)
		}
	}
	for _, query := range []string{"?days=30", "?days=0", "?days=-7", "?days=abc", "?days=365"} {
		rec := get(query)
		var body struct {
			Error string `json:"error"`
		}
		if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Error == "" {
			t.Errorf("GET %q = %d %s, want a 400", query, rec.Code, rec.Body)
		}
	}
}

// F-0708 crit. 18: the report carries cost, so `cerne serve` never has it.
func TestDashboardRouteIsLocalOnly(t *testing.T) {
	bind := func(h scopedHandler) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { h(w, r, t.TempDir(), t.TempDir(), "proj") }
	}
	for _, remoteOnly := range []bool{false, true} {
		mux := http.NewServeMux()
		mountDataRoutes(mux, "", bind, remoteOnly)
		_, pattern := mux.Handler(localRequest(http.MethodGet, "/api/dashboard", nil))
		if mounted := pattern != ""; mounted == remoteOnly {
			t.Errorf("remoteOnly=%v: mounted=%v", remoteOnly, mounted)
		}
	}
}
