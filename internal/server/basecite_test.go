package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0766 crit. 2: each document comes with the title and the state of the base
// ids it cites, read from the local copy.
func TestDocumentDetailsCarryCitedBaseDocs(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	root := t.TempDir()
	origin, owner := filepath.Join(root, "origin.git"), filepath.Join(root, "owner")
	repoDir, projDir := t.TempDir(), t.TempDir()
	write := func(dir, rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must := func(errs ...error) {
		t.Helper()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	must(gitback.InitBare(origin), gitback.Clone(origin, owner), store.InitLayout(owner, store.Project{Name: "Plat"}),
		store.SaveNote(owner, store.Note{ID: "N-9001", Title: "platform rule", State: domain.NoteActive}))
	_, err := gitback.CommitAndPush(owner, "rule")
	must(err)
	write(projDir, ".cernerc", "project_id = \"reader\"\nbackend = \"/srv/reader.git\"\n")
	rows := []map[string]string{{"name": "plat", "backend": filepath.ToSlash(origin), "branch": "main"}}
	must(project.SetSettingValue(projDir, project.BasesSetting, project.ScopeProject, rows),
		app.RefreshBase(projDir, project.LinkedBase{Name: "plat", Backend: filepath.ToSlash(origin), Branch: "main"}),
		store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "here", State: domain.NoteActive}),
		store.SaveDecision(repoDir, store.Decision{ID: "D-0001", Title: "d", State: domain.DecisionActive}),
		store.SaveReference(repoDir, store.Reference{ID: "R-0001", Title: "r", State: domain.ReferenceCurrent}),
		store.SaveRunbook(repoDir, store.Runbook{ID: "RB-0001", Title: "rb", State: domain.RunbookActive}),
		store.SaveResearch(repoDir, store.Research{ID: "Q-0001", Title: "q"}),
		store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "f", State: domain.StateCandidate}))
	for _, rel := range []string{"notes/N-0001.md", "decisions/D-0001.md", "references/R-0001.md", "runbooks/RB-0001.md", "research/Q-0001.md", "features/F-0001/spec.md"} {
		write(repoDir, "content/"+rel, "see [[plat:N-9001]]\n")
	}
	h := New(repoDir, projDir, "reader")
	for _, url := range []string{"/api/notes/N-0001", "/api/decisions/D-0001", "/api/references/R-0001", "/api/runbooks/RB-0001", "/api/research/Q-0001", "/api/features/F-0001"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, url, nil)
		req.Host = "127.0.0.1:7717"
		h.ServeHTTP(rec, req)
		var got struct {
			BaseRefs map[string]app.CitedBaseDoc `json:"base_refs"`
		}
		must(json.Unmarshal(rec.Body.Bytes(), &got))
		if rec.Code != http.StatusOK || got.BaseRefs["plat:N-9001"].Title != "platform rule" || !got.BaseRefs["plat:N-9001"].InForce {
			t.Errorf("%s: %d %+v", url, rec.Code, got.BaseRefs)
		}
	}
}
