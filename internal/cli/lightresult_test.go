package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const waivedBarLine = "Barra: não aplicável (os testes bastam)"

// resultHeadings lists the "## " headings of card id's result.
func resultHeadings(t *testing.T, repoDir, id string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(string(doccheck.StripHTMLComments(body)), "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			out = append(out, h)
		}
	}
	return strings.Join(out, "|")
}

// startCard approves feature seq at level with bar as its bar line and starts it.
func startCard(t *testing.T, projDir, repoDir, title string, seq int, level, bar string) string {
	t.Helper()
	id := newFeature(t, projDir, title, seq)
	writeDocRaw(t, repoDir, id, "spec.md", lightSpec(id, level, bar))
	commitBackend(t, repoDir)
	for _, action := range []string{"approve", "start"} {
		if action == "start" && level != "leve" {
			writeDoc(t, repoDir, id, "plan.md", "---\ncerne_id: "+id+"\n---\n\n# Plano\n\n## Estratégia\n\nFazer.\n")
			commitBackend(t, repoDir)
		}
		if out, err := execCerne(t, "feature", action, id, "--force", "--dir", projDir); err != nil {
			t.Fatalf("%s %s: %v\n%s", action, id, err, out)
		}
	}
	return id
}

// F-0779 crit. 5
func TestResultOfALightCardIsBornShort(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	const short, full = "Resultado|Aceitação", "Resultado|Aceitação|Débitos e follow-ups|Aprendizados e desvios|Gauntlet"
	named := startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve", namedBarLines)
	waived := startCard(t, projDir, repoDir, "Bravo muda contrato", 2, "leve", waivedBarLine)
	std := startCard(t, projDir, repoDir, "Charlie troca formato", 3, "padrão", namedBarLines)
	if out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "O salvar falha", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	// Born approved: its spec goes in at birth, a later rewrite would stale it.
	taskSpec := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(taskSpec, []byte(lightSpec("T-0001", "leve", waivedBarLine)), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "task", "new", "Trocar ícone do botão", "--parent", std, "--file", taskSpec, "--dir", projDir); err != nil {
		t.Fatalf("task new: %v\n%s", err, out)
	}
	for _, id := range []string{"B-0001", "T-0001"} {
		if out, err := execCerne(t, "feature", "start", id, "--force", "--dir", projDir); err != nil {
			t.Fatalf("start %s: %v\n%s", id, err, out)
		}
	}
	for id, want := range map[string]string{named: short + "|Gauntlet", waived: short, std: full, "B-0001": short, "T-0001": short} {
		if got := resultHeadings(t, repoDir, id); got != want {
			t.Errorf("%s result sections = %q, want %q", id, got, want)
		}
	}
}

const shortResult = "---\ncerne_id: F-0001\n---\n\n# Título\n\n## Resultado\n\nEntregue.\n\n## Aceitação\n\n"

// completeLight starts a light feature whose one criterion asks for a test
// mark and completes it with result as given.
func completeLight(t *testing.T, bar, result string) (projDir, repoDir string, out string, err error) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve", bar)
	writeDocRaw(t, repoDir, "F-0001", "result.md", result)
	commitBackend(t, repoDir)
	out, err = execCerne(t, "feature", "complete", "F-0001", "--no-stamp", "--dir", projDir)
	return
}

// F-0779 crit. 6
func TestLightCompleteAcceptsTwoSections(t *testing.T) {
	projDir, _, out, err := completeLight(t, waivedBarLine, shortResult+"critério 1: conferido à mão.\n")
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	lint, _ := execCerne(t, "lint", "--dir", projDir)
	if strings.Contains(lint, "missing template sections") {
		t.Errorf("lint:\n%s", lint)
	}
}

// F-0779 crit. 6
func TestLintOfAShortResultInDevelopment(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve", waivedBarLine)
	writeDocRaw(t, repoDir, "F-0001", "result.md", shortResult+"critério 1: conferido à mão.\n")
	commitBackend(t, repoDir)
	if out, _ := execCerne(t, "lint", "--dir", projDir); strings.Contains(out, "missing template sections") {
		t.Errorf("light result without the optional sections is a finding:\n%s", out)
	}
	writeDocRaw(t, repoDir, "F-0001", "result.md", "---\ncerne_id: F-0001\n---\n\n## Resultado\n\nEntregue.\n")
	commitBackend(t, repoDir)
	out, _ := execCerne(t, "lint", "--dir", projDir)
	if !strings.Contains(out, "missing template sections: "+doclang.Section(doclang.Result, "Acceptance", doclang.PT)+"\n") {
		t.Errorf("light result without its acceptance must be a finding naming only it:\n%s", out)
	}
}

// F-0779 crit. 7
func TestLightCompleteChargesTheSameEvidence(t *testing.T) {
	if _, _, out, err := completeLight(t, waivedBarLine, shortResult+"feito.\n"); !errors.Is(err, app.ErrResultIncomplete) {
		t.Errorf("complete without the criterion = %v\n%s", err, out)
	}
	if _, _, out, err := completeLight(t, namedBarLines, shortResult+"critério 1: conferido à mão.\n"); !errors.Is(err, app.ErrResultIncomplete) {
		t.Errorf("complete without the Gauntlet record = %v\n%s", err, out)
	}
	projDir, _, repoDir := setupProject(t)
	startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "leve", waivedBarLine)
	spec := strings.ReplaceAll(lightSpec("F-0001", "leve", waivedBarLine), " (verificação manual)", "")
	writeDocRaw(t, repoDir, "F-0001", "spec.md", spec)
	writeDocRaw(t, repoDir, "F-0001", "result.md", shortResult+"critério 1: o teste passa.\n")
	mustWrite(t, filepath.Join(projDir, "a_test.go"), "package x\n")
	ev := domain.NewEvent("F-0001", "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) // after the criterion-test rule
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "complete", "F-0001", "--no-stamp", "--dir", projDir); !errors.Is(err, app.ErrCriterionTestMissing) {
		t.Errorf("complete without the test mark = %v\n%s", err, out)
	}
}

// F-0779 crit. 7: only the light card is excused the record of an exempt bar.
func TestStandardCompleteStillChargesTheExemptRecord(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startCard(t, projDir, repoDir, "Alfa ajusta rótulo", 1, "padrão", waivedBarLine)
	writeDocRaw(t, repoDir, "F-0001", "result.md", shortResult+"critério 1: conferido à mão.\n")
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "complete", "F-0001", "--no-stamp", "--dir", projDir); !errors.Is(err, app.ErrResultIncomplete) {
		t.Errorf("complete = %v\n%s", err, out)
	}
}

// F-0779 crit. 8
func TestLightResultKeepsDebtsAndLearnings(t *testing.T) {
	_, repoDir, out, err := completeLight(t, waivedBarLine, shortResult+"critério 1: conferido à mão.\n\n"+
		"## Débitos e follow-ups\n\n- divida-marcada\n\n## Aprendizados e desvios\n\n- licao-marcada\n")
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	if !strings.Contains(out, "licao-marcada") {
		t.Errorf("complete did not put the learning in triage:\n%s", out)
	}
	rows, err := app.AcceptQueue(repoDir)
	if err != nil || len(rows) != 1 || strings.Join(rows[0].Pending, "|") != "divida-marcada" {
		t.Errorf("accept queue = %+v, %v; want the debt as pending", rows, err)
	}
}
