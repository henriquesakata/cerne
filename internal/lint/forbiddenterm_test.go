package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var epoch = time.Unix(0, 0).UTC()

func putDoc(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func putGlossary(t *testing.T, dir, id, term, body string, forbid ...string) {
	t.Helper()
	n := store.Note{ID: id, Title: term, State: domain.NoteActive, Components: []string{"glossary"}, Forbid: forbid, CreatedAt: epoch, UpdatedAt: epoch}
	if err := store.SaveNote(dir, n); err != nil {
		t.Fatal(err)
	}
	putDoc(t, dir, "content/notes/"+id+".md", body)
}

func forbidden(findings []Finding) []Finding {
	var out []Finding
	for _, f := range findings {
		if f.Rule == RuleForbiddenTerm {
			out = append(out, f)
		}
	}
	return out
}

func glossaryDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	putGlossary(t, dir, "N-0001", "Cobrança", "# Cobrança\n\nNão use boleto nem fatura.\n", "boleto", "fatura")
	return dir
}

// F-0550 crit. 7: the finding names the entity, the word, the term and the note.
func TestForbiddenTermFinding(t *testing.T) {
	dir := glossaryDir(t)
	writeLiveFeatureDoc(t, dir, "F-0001", "Linha um.\nO Boleto vence hoje.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := forbidden(findings)
	if len(got) != 1 {
		t.Fatalf("findings = %+v", got)
	}
	f := got[0]
	if f.Entity != "F-0001" || f.File != "content/features/F-0001/spec.md" || f.Line != 2 {
		t.Fatalf("finding = %+v", f)
	}
	for _, want := range []string{`"boleto"`, `"Cobrança"`, "N-0001"} {
		if !strings.Contains(f.Detail, want) {
			t.Fatalf("detail %q lacks %s", f.Detail, want)
		}
	}
}

// F-0550 crit. 8: notes, runbooks and every live feature doc are scanned;
// references, errata and the glossary note itself are not.
func TestForbiddenTermScope(t *testing.T) {
	dir := glossaryDir(t)
	writeLiveFeatureDoc(t, dir, "F-0001", "limpo\n")
	putDoc(t, dir, "content/features/F-0001/result.md", "O boleto saiu.\n")
	putDoc(t, dir, "content/features/F-0001/plan.md", "limpo\n")
	if err := store.SaveNote(dir, store.Note{ID: "N-0002", Title: "Outra", State: domain.NoteActive, Components: []string{"x"}, CreatedAt: epoch, UpdatedAt: epoch}); err != nil {
		t.Fatal(err)
	}
	putDoc(t, dir, "content/notes/N-0002.md", "uma fatura aqui\n")
	if err := store.SaveRunbook(dir, store.Runbook{ID: "RB-0001", Title: "Rodar", State: domain.RunbookActive, CreatedAt: epoch, UpdatedAt: epoch}); err != nil {
		t.Fatal(err)
	}
	putDoc(t, dir, "content/runbooks/RB-0001.md", "emita o boleto\n")
	if err := store.SaveReference(dir, store.Reference{ID: "R-0001", Title: "Ref", State: domain.ReferenceCurrent, CreatedAt: epoch, UpdatedAt: epoch}); err != nil {
		t.Fatal(err)
	}
	putDoc(t, dir, "content/references/R-0001.md", "boleto de terceiros\n")
	putDoc(t, dir, "content/errata/F-0001.md", "boleto na errata\n")

	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range forbidden(findings) {
		files = append(files, f.File)
	}
	want := map[string]bool{
		"content/features/F-0001/result.md": true,
		"content/notes/N-0002.md":           true,
		"content/runbooks/RB-0001.md":       true,
	}
	if len(files) != len(want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
	for _, f := range files {
		if !want[f] {
			t.Fatalf("unexpected scan of %s (all: %v)", f, files)
		}
	}
}

// F-0550 crit. 9: code does not accuse, a longer word does not accuse, and
// ref-to-superseded still reads inside code.
func TestForbiddenTermCodeAndWholeWord(t *testing.T) {
	dir := glossaryDir(t)
	writeLiveFeatureDoc(t, dir, "F-0001", strings.Join([]string{
		"Não use `boleto` nem ``fatura``.",
		"```",
		"boleto",
		"```",
		"~~~",
		"fatura",
		"~~~",
		"Os boletos e a faturada não contam.",
		"Mas D-0003 dentro de `D-0003` ainda é lido.",
	}, "\n"))
	supersededDecisionPair(t, dir)
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := forbidden(findings); len(got) != 0 {
		t.Fatalf("findings = %+v", got)
	}
	if len(refToSuperseded(findings)) != 1 {
		t.Fatalf("ref-to-superseded must keep reading code: %+v", findings)
	}
	// An unclosed fence hides the rest, but the text before it still counts.
	writeLiveFeatureDoc(t, dir, "F-0001", "boleto antes\n```\nfatura\n")
	findings, _ = Run(dir)
	if got := forbidden(findings); len(got) != 1 || !strings.Contains(got[0].Detail, `"boleto"`) {
		t.Fatalf("findings = %+v", got)
	}
}

// F-0550 crit. 10: the finding is a warning: it does not fail the lint.
func TestForbiddenTermIsAdvisory(t *testing.T) {
	f := Finding{Rule: RuleForbiddenTerm}
	if !Advisory(RuleForbiddenTerm) || Blocking(f) {
		t.Fatal("forbidden-term must be advisory")
	}
}

// F-0550 crit. 11: a superseded glossary note's term accuses with the
// successor whatever its length; an ordinary note still skips short titles.
func TestSupersededGlossaryShortTerm(t *testing.T) {
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	old := store.Note{ID: "N-0001", Title: "Pix", State: domain.NoteSuperseded, SupersededBy: "N-0002", Components: []string{"glossary"}, CreatedAt: epoch, UpdatedAt: epoch}
	plain := store.Note{ID: "N-0003", Title: "PR", State: domain.NoteSuperseded, SupersededBy: "N-0002", Components: []string{"x"}, CreatedAt: epoch, UpdatedAt: epoch}
	succ := store.Note{ID: "N-0002", Title: "Transferência", State: domain.NoteActive, Components: []string{"glossary"}, CreatedAt: epoch, UpdatedAt: epoch}
	for _, n := range []store.Note{old, plain, succ} {
		if err := store.SaveNote(dir, n); err != nil {
			t.Fatal(err)
		}
		putDoc(t, dir, "content/notes/"+n.ID+".md", "# "+n.Title+"\n")
	}
	writeLiveFeatureDoc(t, dir, "F-0001", "Pagamos por pix. Abrimos um PR.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	refs := refToSuperseded(findings)
	var feature []Finding
	for _, f := range refs {
		if f.Entity == "F-0001" {
			feature = append(feature, f)
		}
	}
	if len(feature) != 1 || !strings.Contains(feature[0].Detail, "N-0001") || !strings.Contains(feature[0].Detail, "use N-0002") {
		t.Fatalf("findings = %+v", feature)
	}
}

// F-0550 crit. 13: glossary is a marker component, so component-note-only
// does not accuse a glossary note for carrying it.
func TestGlossaryIsMarkerComponent(t *testing.T) {
	notes := []store.Note{{ID: "N-0001", State: domain.NoteActive, Components: []string{"glossary"}}}
	got := componentTagFindings(componentUses(nil, notes, nil, nil, nil, nil), notes)
	for _, f := range got {
		if f.Rule == RuleComponentNoteOnly {
			t.Fatalf("component-note-only accused a glossary note: %+v", f)
		}
	}
}
