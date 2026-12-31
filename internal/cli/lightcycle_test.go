package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// lightSpec is an approvable spec at level (a pt-BR name; "" writes no level
// line) whose bar line is bar.
func lightSpec(id, level, bar string) string {
	body := "---\ncerne_id: " + id + "\n---\n\n# Título\n\n## Problema\n\nProblema real.\n\n" +
		"## Objetivo e critérios de aceitação\n\n1. O sistema faz a coisa (verificação manual).\n\n" +
		"## Decisões do design\n\nN/A.\n\n## Desenho\n\nN/A.\n\n## Verificação\n\n" + bar + "\n\n" +
		"## Execução recomendada (agente)\n\nN/A.\n\n## Fora de escopo\n\nN/A.\n"
	if level != "" {
		body += "\n**Nível:** " + level + "\n"
	}
	return body
}

const namedBarLines = "Barra: fixture de teste — referência nomeada\nPergunta ao juiz: qual é mais claro?"

// approveCard creates feature seq with spec at level and approves it (--force
// crosses the level-missing card impediment).
func approveCard(t *testing.T, projDir, repoDir, title string, seq int, level string) (id, out string) {
	t.Helper()
	id = newFeature(t, projDir, title, seq)
	writeDocRaw(t, repoDir, id, "spec.md", lightSpec(id, level, namedBarLines))
	commitBackend(t, repoDir)
	out, err := execCerne(t, "feature", "approve", id, "--force", "--dir", projDir)
	if err != nil {
		t.Fatalf("approve %s: %v\n%s", id, err, out)
	}
	return id, out
}

func hasDoc(repoDir, id, doc string) bool {
	_, err := os.Stat(filepath.Join(repoDir, "content", "features", id, doc))
	return err == nil
}

var lightLevels = []struct {
	title, level string
	light        bool
}{
	{"Alfa ajusta rótulo", "leve", true},
	{"Bravo muda contrato", "padrão", false},
	{"Charlie troca formato", "avançado", false},
	{"Delta sem nivel", "", false},
}

// F-0779 crit. 1, 2
func TestStartWithoutPlanOnlyAtLightLevel(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	for i, c := range lightLevels {
		id, _ := approveCard(t, projDir, repoDir, c.title, i+1, c.level)
		out, err := execCerne(t, "feature", "start", id, "--dir", projDir)
		switch {
		case c.light && err != nil:
			t.Errorf("start of level %q: %v\n%s", c.level, err, out)
		case !c.light && !errors.Is(err, domain.ErrGatePlanRequired):
			t.Errorf("start of level %q = %v, want the plan gate", c.level, err)
		}
	}
}

// F-0779 crit. 3
func TestNextAndLintFollowTheLevel(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	var ids []string
	for i, c := range lightLevels {
		id, _ := approveCard(t, projDir, repoDir, c.title, i+1, c.level)
		ids = append(ids, id)
		out, err := execCerne(t, "next", id, "--dir", projDir)
		if err != nil {
			t.Fatalf("next %s: %v\n%s", id, err, out)
		}
		if refused := strings.Contains(out, "plan.md"); refused == c.light {
			t.Errorf("next of level %q names plan.md = %v\n%s", c.level, refused, out)
		}
	}
	for _, id := range ids {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		f.State = domain.StateInDevelopment
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	out, _ := execCerne(t, "lint", "--dir", projDir)
	for i, c := range lightLevels {
		accused := lineNames(out, ids[i], "without a real plan.md")
		if accused == c.light {
			t.Errorf("lint of level %q accuses the plan = %v\n%s", c.level, accused, out)
		}
	}
}

// lineNames reports a line of out that holds both words.
func lineNames(out, a, b string) bool {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, a) && strings.Contains(l, b) {
			return true
		}
	}
	return false
}

// F-0779 crit. 4
func TestLightPlanIsStillUsed(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id, _ := approveCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve")
	writeDoc(t, repoDir, id, "plan.md", "---\ncerne_id: "+id+"\n---\n\n# Plano\n\n## Contratos fixados pelo TL\n\nContrato-marcado: manter a assinatura.\n")
	commitBackend(t, repoDir)
	gitIn(t, projDir, "init", "-q", "-b", "main")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "base")
	gitIn(t, projDir, "checkout", "-q", "-b", "feature/x")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "feat")
	out, err := execCerne(t, "gauntlet", "artifact", id, "--dir", projDir)
	if err != nil {
		t.Fatalf("gauntlet artifact: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Contrato-marcado") {
		t.Errorf("critic package without the plan's contract:\n%s", out)
	}
}

// F-0779 crit. 12
func TestApproveLightWritesNoPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	light, out := approveCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve")
	if hasDoc(repoDir, light, "plan.md") {
		t.Error("approve of a light feature created plan.md")
	}
	if !strings.Contains(out, "Next step: 'cerne feature start "+light+"'") || strings.Contains(out, "fill in the plan") {
		t.Errorf("approve of a light feature:\n%s", out)
	}
	std, out := approveCard(t, projDir, repoDir, "Bravo muda contrato", 2, "padrão")
	if !hasDoc(repoDir, std, "plan.md") || !strings.Contains(out, "fill in the plan") {
		t.Errorf("approve of a standard feature lost its plan:\n%s", out)
	}
}

// F-0779 crit. 12
func TestCascadeApproveLightChildWritesNoPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "epic", "new", "Echo épico guarda filhos", "--context", "c", "--component", "test", "--dir", projDir); err != nil {
		t.Fatalf("epic new: %v\n%s", err, out)
	}
	epic := "E-0001"
	var kids []string
	for i := range 2 {
		id := newFeature(t, projDir, lightLevels[i].title, i+1)
		if out, err := execCerne(t, "feature", "reparent", id, epic, "--dir", projDir); err != nil {
			t.Fatalf("reparent: %v\n%s", err, out)
		}
		kids = append(kids, id)
	}
	for i, level := range []string{"leve", "padrão"} {
		writeDocRaw(t, repoDir, kids[i], "spec.md", lightSpec(kids[i], level, namedBarLines))
	}
	writeDocRaw(t, repoDir, epic, "spec.md", lightSpec(epic, "padrão", namedBarLines))
	commitBackend(t, repoDir)
	approved, err := execCerne(t, "feature", "approve", epic, "--force", "--dir", projDir)
	if err != nil {
		t.Fatalf("approve epic: %v\n%s", err, approved)
	}
	for i, want := range []bool{false, true} {
		if f, _ := store.LoadFeature(repoDir, kids[i]); f.State != domain.StateApproved {
			t.Fatalf("child %s = %s, want approved\n%s", kids[i], f.State, approved)
		}
		if got := hasDoc(repoDir, kids[i], "plan.md"); got != want {
			t.Errorf("child %d plan.md = %v, want %v", i, got, want)
		}
	}
}

// F-0779 crit. 13; F-0803 crit. 12: no start sends the builder to tick or cite
// in the plan, with a plan written or not.
func TestStartWithoutPlanNamesNoPlan(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	light, _ := approveCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve")
	std, _ := approveCard(t, projDir, repoDir, "Bravo muda contrato", 2, "padrão")
	writeDoc(t, repoDir, std, "plan.md", "---\ncerne_id: "+std+"\n---\n\n# Plano\n\n## Estratégia\n\nFazer.\n")
	commitBackend(t, repoDir)
	parent, _ := approveCard(t, projDir, repoDir, "Charlie troca formato", 3, "avançado")
	if out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "O salvar falha", "--level", "padrão", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	// Born approved: its spec goes in at birth, a later rewrite would stale it.
	taskSpec := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(taskSpec, []byte(lightSpec("T-0001", "leve", "Barra: não aplicável (os testes bastam)")), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "task", "new", "Trocar ícone do botão", "--parent", parent, "--file", taskSpec, "--dir", projDir); err != nil {
		t.Fatalf("task new: %v\n%s", err, out)
	}
	for id, names := range map[string]bool{light: false, "B-0001": false, "T-0001": false, std: false} {
		out, err := execCerne(t, "feature", "start", id, "--force", "--dir", projDir)
		if err != nil {
			t.Fatalf("start %s: %v\n%s", id, err, out)
		}
		if got := strings.Contains(out, "plan.md"); got != names {
			t.Errorf("start %s names plan.md = %v, want %v\n%s", id, got, names, out)
		}
	}
}
