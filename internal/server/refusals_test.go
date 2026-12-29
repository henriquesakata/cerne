package server

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0775 crit. 1: the screen and the chat receive the whole list, under the
// status the first problem had before.
func TestCreationRefusalListOverHTTP(t *testing.T) {
	const spec = `"spec_body":"# X\n\nCorpo.\n\n## Problema\n\nX.\n\n## Objetivo e critérios de aceitação\n\nX.\n\n## Decisões do design\n\nX.\n\n## Desenho\n\nX.\n\n## Verificação\n\nX.\n\n## Execução recomendada (agente)\n\nX.\n\n## Fora de escopo\n\nX.\n"`
	repoDir, projDir, _ := newGitBackend(t)
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0002", Title: "Exportar relatórios em CSV", State: domain.StateCandidate, Components: []string{"testing"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProject(repoDir, store.Project{Name: "demo", Modules: []string{"core"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveIdea(repoDir, store.Idea{ID: "I-0001", Title: "Exportar relatórios em CSV agora", State: domain.IdeaActive}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	h := New(repoDir, projDir, "proj-refusals")
	for _, tc := range []struct {
		name, path, body string
		status           int
		want             []string
	}{
		{"facet first", "/api/features", `{"title":"Exportar relatórios em CSV agora","facets":["bogus"]}`,
			http.StatusUnprocessableEntity, []string{"2 problems", "unknown facet: bogus", "F-0002"}},
		{"chat, similar first", "/api/chat/register", `{"title":"Exportar relatórios em CSV agora","components":["tests"],` + spec + `}`,
			http.StatusConflict, []string{"already exists: F-0002", `the existing \"testing\"`}},
		{"chat, facet first", "/api/chat/register", `{"title":"Exportar relatórios em CSV agora","facets":["bogus"],` + spec + `}`,
			http.StatusUnprocessableEntity, []string{"2 problems", "unknown facet: bogus", "F-0002"}},
		{"chat, facet before the bad parent", "/api/chat/register", `{"title":"Outra coisa","facets":["bogus"],"parent":"F-9999",` + spec + `}`,
			http.StatusUnprocessableEntity, []string{"2 problems", "unknown facet: bogus", "parent feature (epic) not found"}},
		{"chat, bad parent first is dropped", "/api/chat/register", `{"title":"Outra coisa","components":["tests"],"parent":"F-9999",` + spec + `}`,
			http.StatusUnprocessableEntity, []string{`the existing \"testing\"`}},
		{"idea promote, module first", "/api/ideas/I-0001/promote", `{"module":"nope"}`,
			http.StatusUnprocessableEntity, []string{"2 problems", "does not exist in the project", "F-0002"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			rec := doJSON(t, h, http.MethodPost, tc.path, tc.body, &got)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			for _, w := range tc.want {
				if !strings.Contains(rec.Body.String(), w) {
					t.Errorf("body lacks %q: %s", w, rec.Body.String())
				}
			}
		})
	}
}

// F-0775 crit. 7: a dream decision keeps the status of its first problem.
func TestDreamRefusalStatusIsTheFirstProblems(t *testing.T) {
	list := app.Refused([]error{errors.New("--module is required"), app.ErrSimilarExists})
	if got := dreamDecisionStatus(list); got != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", got)
	}
}
