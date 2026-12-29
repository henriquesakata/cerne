package server

import (
	"net/http"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The UI's approve takes a critic-only bar with no judge question.
// F-0772 crit. 1
func TestTransitionApproveTakesCriticOnlyBar(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	writeDoc(t, repoDir, "F-0001", "spec.md", "---\ncerne_id: F-0001\n---\n\n# Título\n\n**Nível:** leve\n\n## Problema\n\nReal.\n\n## Objetivo e critérios de aceitação\n\n1. um\n\n## Decisões do design\n\nN/A.\n\n## Desenho\n\nN/A.\n\n## Verificação\n\nBarra: só o crítico (regra de gate)\n\n## Execução recomendada (agente)\n\nN/A.\n\n## Fora de escopo\n\nN/A.\n")
	commitBackend(t, repoDir)
	rec := doJSON(t, New(repoDir, projDir, ""), http.MethodPost, "/api/features/F-0001/transition", `{"action":"approve"}`, &map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body.String())
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateApproved {
		t.Fatalf("state = %s, want approved", f.State)
	}
}
