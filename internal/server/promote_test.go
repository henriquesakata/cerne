package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// promoteServer is a project with one candidate note and a linked base.
func promoteServer(t *testing.T) (h http.Handler, repoDir, projDir, baseRepo string) {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "")
	repoDir, projDir, origin := newGitBackend(t)
	baseRepo, _, baseOrigin := newGitBackend(t)
	cernerc := "project_id = \"reader\"\nbackend = \"" + filepath.ToSlash(origin) + "\"\n" +
		"[knowledge]\nbases = [{name = \"plat\", backend = \"" + filepath.ToSlash(baseOrigin) + "\"}]\n"
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateCandidateNote(repoDir, projDir, "a rule that serves all", "body", nil, nil, nil, nil, "", nil, false, "plat"); err != nil {
		t.Fatal(err)
	}
	return New(repoDir, projDir, ""), repoDir, projDir, baseRepo
}

// F-0767 crit. 14: the screen reads the candidates, gets the table and promotes
// what the person saw, through the same functions as the command.
func TestPromoteRoutes(t *testing.T) {
	h, repoDir, _, _ := promoteServer(t)
	var state struct {
		Candidates map[string]string `json:"note_candidates"`
		Bases      []string          `json:"linked_bases"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/state", "", &state); rec.Code != http.StatusOK || state.Candidates["N-0001"] != "plat" || len(state.Bases) != 1 {
		t.Fatalf("state = %d %+v", rec.Code, state)
	}
	var table app.PromoteTable
	rec := doJSON(t, h, http.MethodPost, "/api/notes/promote/table", `{"to":"plat","notes":[{"id":"N-0001"}]}`, &table)
	if rec.Code != http.StatusOK || len(table.Rows) != 1 || table.Rows[0].Action != app.PromoteCreate {
		t.Fatalf("table = %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Results []struct{ ID, Line, Error string } `json:"results"`
	}
	seen := strings.TrimSpace(rec.Body.String())
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote", `{"table":`+seen+`}`, &got)
	if rec.Code != http.StatusOK || len(got.Results) != 1 || got.Results[0].Error != "" || !strings.Contains(got.Results[0].Line, "created in plat; retired here") {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if n, err := store.LoadNote(repoDir, "N-0001"); err != nil || n.PromotedTo == nil {
		t.Fatalf("%+v %v", n, err)
	}
	// A row that changed since the screen showed it is refused.
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote", `{"table":`+seen+`}`, &got)
	if rec.Code != http.StatusOK || got.Results[0].Error != "" || !strings.Contains(got.Results[0].Line, "nothing to do") {
		t.Fatalf("again = %d %s", rec.Code, rec.Body)
	}
	var e map[string]any
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/promote/table", `{"to":"nowhere","notes":[{"id":"N-0001"}]}`, &e); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown base = %d %s", rec.Code, rec.Body)
	}
}

// F-0767 crit. 14: only this machine's cerne ui: another host is refused and
// 'cerne serve' does not mount the routes.
func TestPromoteRoutesAreLocal(t *testing.T) {
	h, _, _, _ := promoteServer(t)
	for _, path := range []string{"/api/notes/promote", "/api/notes/promote/table"} {
		var e map[string]any
		rec := doJSONWith(t, h, http.MethodPost, path, `{}`, map[string]string{"Host": "evil.example"}, &e)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s from another host = %d", path, rec.Code)
		}
	}
	found := 0
	for _, r := range dataRoutes() {
		if strings.HasPrefix(r.pattern, "/notes/promote") {
			found++
			if r.remote {
				t.Errorf("%s is mounted by cerne serve", r.pattern)
			}
		}
	}
	if found != 2 {
		t.Fatalf("routes = %d, want 2", found)
	}
}
