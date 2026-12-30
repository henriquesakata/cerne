package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0809 crit. 8: the Search and Ask screens get the ids of the ideas alike,
// only in a knowledge project, and the project list says which one it is.
func TestSearchAndAskIdeas(t *testing.T) {
	repoDir, projDir := newBackend(t)
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "proj-ideas", Backend: repoDir}); err != nil {
		t.Fatal(err)
	}
	idea := store.Idea{ID: "I-0001", Title: "Pesquisar outbox pattern", State: domain.IdeaActive}
	if err := store.SaveIdea(repoDir, idea); err != nil {
		t.Fatal(err)
	}
	h := New(repoDir, projDir, "proj-ideas")
	ids := func() (found [][]string) {
		t.Helper()
		for _, c := range [][3]string{{http.MethodGet, "/api/search?q=outbox+pattern", ""}, {http.MethodPost, "/api/ask", `{"query":"outbox pattern"}`}} {
			var got struct {
				Ideas *app.IdeaNotice `json:"ideas"`
			}
			if rec := doJSON(t, h, c[0], c[1], c[2], &got); rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", c[1], rec.Code, rec.Body)
			}
			if got.Ideas != nil {
				found = append(found, got.Ideas.IDs)
			}
		}
		return found
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	if got := ids(); got != nil || newProjectInfo("p", "P", projDir).Knowledge {
		t.Errorf("code project with the flow off: %v, want no notice and no mark", got)
	}
	if err := project.SetSetting(projDir, "project.knowledge", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	got := ids()
	if len(got) != 2 || !slices.Equal(got[0], []string{idea.ID}) || !slices.Equal(got[1], []string{idea.ID}) {
		t.Errorf("ideas = %v, want %s in search and ask", got, idea.ID)
	}
	if !newProjectInfo("p", "P", projDir).Knowledge {
		t.Error("the project list misses the knowledge mark")
	}

	// The remote serve has no ideas route, so it names none.
	rec := httptest.NewRecorder()
	markRemote(func(w http.ResponseWriter, r *http.Request) { handleSearch(w, r, repoDir, projDir, "proj-ideas") })(rec, localRequest(http.MethodGet, "/api/search?q=outbox+pattern", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), idea.ID) {
		t.Errorf("remote: %d %s", rec.Code, rec.Body)
	}
}
