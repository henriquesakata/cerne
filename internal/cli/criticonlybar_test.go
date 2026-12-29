package cli

import (
	"strings"
	"testing"
)

// The CLI checks and approves a critic-only bar with no judge question, and
// refuses a malformed one naming what is missing.
// F-0772 crit. 1
func TestApproveCLITakesCriticOnlyBar(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Feature só com o crítico", 1)
	spec := func(bar string) string {
		return "---\ncerne_id: " + id + "\n---\n\n# Título\n\n**Nível:** leve\n\nProblema real descrito aqui.\n\n## Verificação\n\n" + bar + "\n"
	}
	writeDoc(t, repoDir, id, "spec.md", spec("Barra: só o crítico"))
	commitBackend(t, repoDir)
	out, err := execCerne(t, "feature", "approve", id, "--check", "--dir", projDir)
	if err == nil || !strings.Contains(out, `malformed "Barra:" line: "só o crítico" needs its one-line reason in parentheses`) {
		t.Fatalf("check of a malformed line: err %v\n%s", err, out)
	}
	writeDoc(t, repoDir, id, "spec.md", spec("Barra: só o crítico (regra de gate)"))
	commitBackend(t, repoDir)
	if out, err = execCerne(t, "feature", "approve", id, "--check", "--dir", projDir); err != nil {
		t.Fatalf("check: %v\n%s", err, out)
	}
	out, err = execCerne(t, "feature", "approve", id, "--dir", projDir)
	if err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Accepted bar: Barra: só o crítico (regra de gate)") || strings.Contains(out, "judge question") {
		t.Fatalf("approve confirmation:\n%s", out)
	}
}
