package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0803 crit. 14: the server refuses the plan roast with a clear message and
// writes nothing; an unknown target is still a client error.
func TestPlanRoastIsRefused(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t) // seeds F-0001
	writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "## Objetivo e critérios de aceitação\n\n1. QUANDO x O SISTEMA DEVE y."))
	writeDoc(t, repoDir, "F-0001", "plan.md", realDoc("F-0001", "Uma armadilha."))
	for body, want := range map[string]int{`{"doc":"plan"}`: http.StatusGone, `{"doc":"xpto"}`: http.StatusBadRequest} {
		var errBody map[string]string
		rec := doJSON(t, New(repoDir, projDir, "proj-diagram"), http.MethodPost, "/api/features/F-0001/roast", body, &errBody)
		if rec.Code != want {
			t.Errorf("%s: status = %d, want %d: %s", body, rec.Code, want, rec.Body.String())
		}
		if body == `{"doc":"plan"}` && !strings.Contains(errBody["error"], "plan roast was removed") {
			t.Errorf("message = %q", errBody["error"])
		}
	}
	if files, _ := filepath.Glob(filepath.Join(repoDir, "content", "artifacts", "F-0001", "*")); len(files) != 0 {
		t.Errorf("a refused roast wrote %v", files)
	}
}

// F-0803 crit. 15: an old plan roast round stays in the backend and shows
// neither among the spec's rounds nor among the diagrams.
func TestOldPlanRoastRoundIsHidden(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	name := "plan-roast-20260815T120000.000000000Z.md"
	writeArtifact(t, repoDir, "F-0001", name, "# Roast do plano\n\nRodada: 2026-08-15T12:00:00Z\n")
	rec := doJSON(t, New(repoDir, projDir, "proj-diagram"), http.MethodGet, "/api/features/F-0001", "", &struct{}{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); strings.Contains(body, "plan-roast") || strings.Contains(body, "plan_roast") {
		t.Errorf("the old round shows:\n%s", body)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "content", "artifacts", "F-0001", name)); err != nil {
		t.Errorf("the round left the backend: %v", err)
	}
}
