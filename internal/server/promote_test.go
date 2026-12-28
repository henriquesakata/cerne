package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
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
		Results []app.PromoteResult `json:"results"`
	}
	seen := strings.TrimSpace(rec.Body.String())
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote", `{"table":`+seen+`}`, &got)
	if rec.Code != http.StatusOK || len(got.Results) != 1 || got.Results[0].Action != app.PromoteCreate || got.Results[0].Target != "plat:N-0001" && got.Results[0].Target != "plat:N-0002" || got.Results[0].Kept {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if n, err := store.LoadNote(repoDir, "N-0001"); err != nil || n.PromotedTo == nil {
		t.Fatalf("%+v %v", n, err)
	}
	// A row that changed since the screen showed it is refused.
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote", `{"table":`+seen+`}`, &got)
	if rec.Code != http.StatusOK || got.Results[0].Action != app.PromoteDone {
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

// F-0767 crit. 14: the screen writes its own sentences, so each refusal, result
// and failure comes as a code and its values.
func TestPromoteRoutesGiveCodes(t *testing.T) {
	h, _, _, baseRepo := promoteServer(t)
	now := time.Now().UTC()
	if err := store.SaveNote(baseRepo, store.Note{ID: "N-0001", Title: "a rule that serves all", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, baseRepo)

	var table struct {
		Base string
		Rows []struct {
			Refusals []struct {
				Code   string
				Values map[string]string
			}
		}
	}
	rec := doJSON(t, h, http.MethodPost, "/api/notes/promote/table", `{"to":"plat","notes":[{"id":"N-0001"},{"id":"N-0009"}]}`, &table)
	if len(table.Rows) != 2 || len(table.Rows[0].Refusals) != 1 || table.Rows[0].Refusals[0].Code != "similar" ||
		table.Rows[0].Refusals[0].Values["target"] != "plat:N-0001" || table.Rows[1].Refusals[0].Code != "not_found" {
		t.Fatalf("table = %s", rec.Body)
	}
	seen := strings.TrimSpace(rec.Body.String())
	type result struct {
		ID, Action, Target string
		Kept               bool
		Line               string
		Failure            *struct {
			Code     string
			Refusals []struct{ Code string }
		}
	}
	var got struct{ Results []result }
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote", `{"table":`+seen+`}`, &got)
	if len(got.Results) != 2 || got.Results[0].Failure == nil || got.Results[0].Failure.Code != "refused" ||
		got.Results[0].Failure.Refusals[0].Code != "similar" {
		t.Fatalf("promote = %s", rec.Body)
	}
	// forced by the row, as the screen sends it
	got.Results = nil
	forced := strings.Replace(seen, `"id": "N-0001",`, `"id": "N-0001", "force": true,`, 1)
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote", `{"table":`+forced+`}`, &got)
	if r := got.Results[0]; r.Failure != nil || r.Action != "create" || r.Target != "plat:N-0002" || r.Kept || r.Line != "" {
		t.Fatalf("forced = %s", rec.Body)
	}
	var e struct {
		Code   string
		Values map[string]string
	}
	rec = doJSON(t, h, http.MethodPost, "/api/notes/promote/table", `{"to":"nowhere","notes":[{"id":"N-0001"}]}`, &e)
	if e.Code != "no_such_base" || e.Values["base"] != "nowhere" {
		t.Fatalf("unknown base = %s", rec.Body)
	}
}

// F-0767 crit. 10: the note's page gets the base's name of today.
func TestPromoteNoteDetailNamesTheBase(t *testing.T) {
	h, repoDir, projDir, _ := promoteServer(t)
	table, err := app.PromoteRows(repoDir, projDir, []app.PromoteNote{{ID: "N-0001"}}, "plat")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := app.Promote(repoDir, projDir, table); err != nil || got[0].Err != nil {
		t.Fatalf("%v %+v", err, got)
	}
	var detail struct {
		PromotedBase string `json:"promoted_base"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/notes/N-0001", "", &detail); detail.PromotedBase != "plat" {
		t.Fatalf("detail = %s", rec.Body)
	}
}
