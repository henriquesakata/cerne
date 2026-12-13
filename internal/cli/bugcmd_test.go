package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// T-0006 criterion 1: `bug new` mints B-0001 on its own sequence with the
// three-section report and the pre-filled bar line; a human at the terminal
// gets it already approved.
func TestBugNewMintsBPrefix(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "O salvar falha", "--level", "leve", "--dir", projDir)
	if err != nil {
		t.Fatalf("bug new: %v\noutput: %s", err, out)
	}
	if !strings.Contains(out, "B-0001 created (approved)") || !strings.Contains(out, "cerne feature start B-0001") {
		t.Fatalf("output = %q, want the creation line and the start hint", out)
	}
	f, err := store.LoadFeature(repoDir, "B-0001")
	if err != nil || f.State != domain.StateApproved || f.Origin != "human" {
		t.Fatalf("LoadFeature = %+v, %v; want B-0001 approved human", f, err)
	}
	raw, err := os.ReadFile(app.FeatureDocPath(repoDir, "B-0001", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	spec := string(raw)
	for _, want := range []string{"## Contexto\nO salvar falha", "## Como reproduzir", "## Esperado × obtido", "Barra: não aplicável (correção com teste de regressão)"} {
		if !strings.Contains(spec, want) {
			t.Errorf("spec missing %q:\n%s", want, spec)
		}
	}
}

// An agent session without --on-behalf asked for the bug itself: candidate.
func TestBugNewAgentBornCandidate(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "agent")
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "bug", "new", "Achado pelo agente", "--context", "ctx", "--origin", "agent", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\noutput: %s", err, out)
	}
	f, _ := store.LoadFeature(repoDir, "B-0001")
	if f.State != domain.StateCandidate || f.Origin != "agent" {
		t.Fatalf("bug = %+v, want candidate agent", f)
	}
	if out, err := execCerne(t, "bug", "new", "Relatado", "--context", "ctx2", "--on-behalf", "salvar quebrou", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new --on-behalf: %v\noutput: %s", err, out)
	}
	g, _ := store.LoadFeature(repoDir, "B-0002")
	if g.State != domain.StateApproved || g.Origin != "human" {
		t.Fatalf("bug = %+v, want approved human", g)
	}
}

// A --file report without a valid bar line gets the pre-filled one; a report
// that carries its own valid bar is left as written.
func TestBugNewFileBar(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	spec := func(id string) string {
		raw, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	noBar := write("a.md", "## Contexto\nfalha\n\n## Como reproduzir\n1. x\n\n## Esperado × obtido\ny\n")
	if out, err := execCerne(t, "bug", "new", "Sem barra", "--file", noBar, "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	if !strings.Contains(spec("B-0001"), "Barra: não aplicável (correção com teste de regressão)") {
		t.Errorf("bar line not appended:\n%s", spec("B-0001"))
	}
	own := "Barra: não aplicável (typo de texto) — padrão alternativo: revisão visual"
	withBar := write("b.md", "## Contexto\nfalha2\n\n"+own+"\n")
	if out, err := execCerne(t, "bug", "new", "Com barra", "--file", withBar, "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	got := spec("B-0002")
	if !strings.Contains(got, own) || strings.Count(got, "Barra:") != 1 {
		t.Errorf("own bar must stay alone:\n%s", got)
	}
}

// T-0006 criterion 7: accept stays human for a bug of human origin — an agent
// is refused with ErrHumanGate and the state is untouched; a human reaches done.
func TestAcceptBugStaysHuman(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "falha", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "start", "B-0001", "--dir", projDir); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	writeDoc(t, repoDir, "B-0001", "result.md", realDoc("B-0001", "Corrigido com teste de regressão."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "feature", "complete", "B-0001", "--dir", projDir); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	t.Setenv("CERNE_ACTOR", "agent")
	if _, err := execCerne(t, "feature", "accept", "B-0001", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("accept by an agent err = %v, want ErrHumanGate", err)
	}
	if f, _ := store.LoadFeature(repoDir, "B-0001"); f.State != domain.StateImplemented {
		t.Fatalf("state after refused accept = %s, want implemented", f.State)
	}
	t.Setenv("CERNE_ACTOR", "")
	if out, err := execCerne(t, "feature", "accept", "B-0001", "--dir", projDir); err != nil {
		t.Fatalf("accept by a human: %v\n%s", err, out)
	}
	if f, _ := store.LoadFeature(repoDir, "B-0001"); f.State != domain.StateDone {
		t.Fatalf("state = %s, want done", f.State)
	}
}

func TestBugNewRequiresContext(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if _, err := execCerne(t, "bug", "new", "Sem relato", "--dir", projDir); err == nil {
		t.Fatal("want the context gate for bug new")
	}
}

// B-0003: the agent route fills every report section from flags, like the UI
// form; an omitted optional field keeps its template comment; --steps and
// --expected cannot ride along with --file.
func TestBugNewStepsExpectedFlags(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	spec := func(id string) string {
		raw, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if out, err := execCerne(t, "bug", "new", "Tudo", "--context", "ctx", "--steps", "1. abrir", "--expected", "salva × falha", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	for _, want := range []string{"## Contexto\nctx\n", "## Como reproduzir\n1. abrir\n", "## Esperado × obtido\nsalva × falha\n", "Barra: não aplicável (correção com teste de regressão)"} {
		if !strings.Contains(spec("B-0001"), want) {
			t.Errorf("spec missing %q:\n%s", want, spec("B-0001"))
		}
	}
	if out, err := execCerne(t, "bug", "new", "So passos", "--context", "ctx", "--steps", "1. abrir", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	if s := spec("B-0002"); !strings.Contains(s, "## Como reproduzir\n1. abrir\n") || !strings.Contains(s, "## Esperado × obtido\n<!--") {
		t.Errorf("only --steps:\n%s", s)
	}
	if out, err := execCerne(t, "bug", "new", "So esperado", "--context", "ctx", "--expected", "deveria salvar", "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	if s := spec("B-0003"); !strings.Contains(s, "## Esperado × obtido\ndeveria salvar\n") || !strings.Contains(s, "## Como reproduzir\n<!--") {
		t.Errorf("only --expected:\n%s", s)
	}
	f := filepath.Join(t.TempDir(), "r.md")
	if err := os.WriteFile(f, []byte("## Contexto\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "bug", "new", "Conflito", "--file", f, "--steps", "s", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Fatalf("--file with --steps: err = %v, out = %s; want mutually exclusive", err, out)
	}
	if _, lerr := store.LoadFeature(repoDir, "B-0004"); lerr == nil {
		t.Error("a refused bug new must not write a card")
	}
}

// bugSpec reads the spec a bug new wrote.
func bugSpec(t *testing.T, repoDir, id string) string {
	t.Helper()
	raw, err := os.ReadFile(app.FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// F-0611 crit. 3: --level writes the level line on top of the report, in the
// project's language, and takes either language's value.
func TestBugNewLevelLine(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	for _, tc := range []struct{ lang, level, want string }{
		{"pt-BR", "padrão", "**Nível:** padrão\n"},
		{"pt-BR", "standard", "**Nível:** padrão\n"},
		{"en", "padrão", "**Level:** standard\n"},
		{"en", "Advanced", "**Level:** advanced\n"},
	} {
		t.Run(tc.lang+"/"+tc.level, func(t *testing.T) {
			projDir, _, repoDir := setupProjectIn(t, tc.lang)
			if out, err := execCerne(t, "bug", "new", "Salvar quebra", "--context", "falha", "--level", tc.level, "--dir", projDir); err != nil {
				t.Fatalf("bug new: %v\n%s", err, out)
			}
			spec := bugSpec(t, repoDir, "B-0001")
			if !strings.Contains(spec, "\n"+tc.want+"\n## ") {
				t.Fatalf("spec does not open with %q:\n%s", tc.want, spec)
			}
		})
	}
	// --file without a level line takes the flag's line on top.
	projDir, _, repoDir := setupProject(t)
	f := filepath.Join(t.TempDir(), "r.md")
	if err := os.WriteFile(f, []byte("## Contexto\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "bug", "new", "Arquivo", "--file", f, "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new --file: %v\n%s", err, out)
	}
	if spec := bugSpec(t, repoDir, "B-0001"); !strings.Contains(spec, "\n**Nível:** leve\n\n## Contexto") {
		t.Fatalf("--file spec lacks the level on top:\n%s", spec)
	}
	// A report that opens with an H1 keeps it first: the line goes before the
	// first section, after the heading.
	h1 := filepath.Join(t.TempDir(), "h1.md")
	if err := os.WriteFile(h1, []byte("# Titulo do relato\n\nintro\n\n## Contexto\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "bug", "new", "--file", h1, "--level", "leve", "--dir", projDir); err != nil {
		t.Fatalf("bug new --file with H1: %v\n%s", err, out)
	}
	spec := bugSpec(t, repoDir, "B-0002")
	h, l, c := strings.Index(spec, "# Titulo do relato"), strings.Index(spec, "**Nível:** leve"), strings.Index(spec, "## Contexto")
	if h < 0 || l < h || c < l {
		t.Fatalf("level line is not between the H1 and the first section:\n%s", spec)
	}
}

// F-0611 crit. 4, 5, 6: a value outside the set, no level at all, and a level
// given twice each refuse, name the way out and write no card; a --file report
// that carries its own level passes without the flag.
func TestBugNewLevelRefusals(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	projDir, _, repoDir := setupProject(t)
	dir := t.TempDir()
	withLevel := filepath.Join(dir, "with.md")
	if err := os.WriteFile(withLevel, []byte("**Nível:** leve\n\n## Contexto\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	noLevel := filepath.Join(dir, "without.md")
	if err := os.WriteFile(noLevel, []byte("## Contexto\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want error
		in   string
	}{
		{"out of the set", []string{"--context", "c", "--level", "médio"}, errBugLevelInvalid, "light, standard, advanced"},
		{"flags, no level", []string{"--context", "c"}, errBugLevelRequired, "--level"},
		{"file, no level", []string{"--file", noLevel}, errBugLevelRequired, "--level"},
		{"flag and file line", []string{"--file", withLevel, "--level", "leve"}, errBugLevelTwice, "already carries the level"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := execCerne(t, append([]string{"bug", "new", "Titulo", "--dir", projDir}, tc.args...)...)
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.in) {
				t.Fatalf("err = %v, want %v mentioning %q", err, tc.want, tc.in)
			}
			if _, lerr := store.LoadFeature(repoDir, "B-0001"); lerr == nil {
				t.Fatal("a refused bug new wrote a card")
			}
		})
	}
	if out, err := execCerne(t, "bug", "new", "Com linha", "--file", withLevel, "--dir", projDir); err != nil {
		t.Fatalf("file with its own level: %v\n%s", err, out)
	}
	if spec := bugSpec(t, repoDir, "B-0001"); strings.Count(spec, "Nível") != 1 {
		t.Fatalf("the report's own level line must stay alone:\n%s", spec)
	}
}

// F-0611 crit. 7: the help of bug new says the level is charged here, and its
// examples pass it.
func TestBugNewHelpChargesTheLevel(t *testing.T) {
	out, err := execCerne(t, "bug", "new", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"requires a level", "--level <light|standard|advanced>"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lacks %q:\n%s", want, out)
		}
	}
}
