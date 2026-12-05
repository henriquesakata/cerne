package server

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// harvestServer builds a project whose memory folder is a fixture under a
// temp Claude root: no test reads the machine's real memory.
func harvestServer(t *testing.T) (h http.Handler, repoDir, projDir, mem string) {
	t.Helper()
	repoDir, projDir, _ = newGitBackend(t)
	root := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", root)
	t.Setenv("HOME", t.TempDir())
	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(projDir, "-")
	mem = filepath.Join(root, "projects", slug, "memory")
	if err := os.MkdirAll(mem, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, c := range map[string]string{
		"MEMORY.md": "- [Gitea token scope](gitea.md) — x\n",
		"gitea.md":  "---\ntype: project\n---\nThe PR token needs repository scope.\n",
		"me.md":     "---\ntype: user\n---\nI like terse answers.\n",
	} {
		if err := os.WriteFile(filepath.Join(mem, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return New(repoDir, projDir, ""), repoDir, projDir, mem
}

// F-0576 crit. 8 (server)
func TestHarvestRoutes(t *testing.T) {
	h, _, _, mem := harvestServer(t)
	var list struct {
		Items []app.HarvestItem `json:"items"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/notes/harvest", "", &list); rec.Code != http.StatusOK || len(list.Items) != 2 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if list.Items[0].File != "gitea.md" || list.Items[0].Verdict != "propose" || !strings.Contains(list.Items[0].Body, "repository scope") {
		t.Fatalf("items = %+v", list.Items)
	}
	var e map[string]any
	// not proposed: 422, nothing written
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/harvest", `{"file":"me.md"}`, &e); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("local item = %d %s", rec.Code, rec.Body)
	}
	// a name outside the listing: 422
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/harvest", `{"file":"../gitea.md","force":true}`, &e); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("traversal = %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Note store.Note `json:"note"`
	}
	body := `{"file":"gitea.md","title":"Token do Gitea","facets":["infra"],"components":["gitea"],"gist":"scope it"}`
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/harvest", body, &got); rec.Code != http.StatusCreated || got.Note.Title != "Token do Gitea" || got.Note.Gist != "scope it" {
		t.Fatalf("take = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/notes/harvest", "", &list); rec.Code != http.StatusOK || list.Items[0].State != "harvested" || list.Items[0].Note != got.Note.ID {
		t.Fatalf("after take = %d %+v", rec.Code, list.Items)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/harvest/leave", `{"file":"me.md"}`, &e); rec.Code != http.StatusOK {
		t.Fatalf("leave = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/notes/harvest", "", &list); list.Items[1].State != "left" {
		t.Fatalf("after leave = %d %+v", rec.Code, list.Items)
	}
	if raw, _ := os.ReadFile(filepath.Join(mem, "gitea.md")); !strings.Contains(string(raw), "repository scope") {
		t.Fatal("memory file changed")
	}
}

// F-0576 crit. 3 (server): the duplicate guard answers 409, as on the other note routes.
func TestHarvestRouteDuplicateIs409(t *testing.T) {
	h, repoDir, projDir, _ := harvestServer(t)
	if _, err := app.CreateNote(repoDir, projDir, "Gitea token scope", "corpo real da nota", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	var e map[string]any
	if rec := doJSON(t, h, http.MethodPost, "/api/notes/harvest", `{"file":"gitea.md","force":true}`, &e); rec.Code != http.StatusConflict {
		t.Fatalf("dup = %d %s", rec.Code, rec.Body)
	}
}

// F-0576 crit. 5 (server): a record that cannot be written after the note exists
// is a 201 with a warning, not a failure.
func TestHarvestRouteRecordFailureIsAWarning(t *testing.T) {
	h, repoDir, _, _ := harvestServer(t)
	if err := os.Mkdir(filepath.Join(filepath.Dir(repoDir), "noteharvest.ndjson"), 0o755); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Note    store.Note `json:"note"`
		Warning string     `json:"warning"`
	}
	rec := doJSON(t, h, http.MethodPost, "/api/notes/harvest", `{"file":"gitea.md"}`, &got)
	if rec.Code != http.StatusCreated || got.Note.ID == "" || !strings.Contains(got.Warning, "not remembered") {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}
