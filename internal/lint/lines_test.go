package lint

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func linesOf(fs []Finding) []int {
	var out []int
	for _, f := range fs {
		out = append(out, f.Line)
	}
	slices.Sort(out)
	return out
}

// F-0550 crit. 7: one finding per (document, word, line): the same word on two
// lines is two findings, twice on one line is one.
func TestForbiddenTermOnePerLine(t *testing.T) {
	dir := glossaryDir(t)
	writeLiveFeatureDoc(t, dir, "F-0001", "um boleto aqui\nsem nada\nOutro Boleto, e mais um boleto.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := forbidden(findings)
	if !slices.Equal(linesOf(got), []int{1, 3}) {
		t.Fatalf("lines = %v, want [1 3]: %+v", linesOf(got), got)
	}
	for _, f := range got {
		if !strings.Contains(f.Detail, `uses "boleto" — the project's term is "Cobrança" (N-0001)`) {
			t.Fatalf("detail = %q", f.Detail)
		}
	}
}

func supersededPair(t *testing.T, glossary bool) string {
	t.Helper()
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	comps := []string{"x"}
	if glossary {
		comps = []string{"glossary"}
	}
	old := store.Note{ID: "N-0004", Title: "Colaborador", State: domain.NoteSuperseded, SupersededBy: "N-0003", Components: comps, CreatedAt: epoch, UpdatedAt: epoch}
	succ := store.Note{ID: "N-0003", Title: "Membro", State: domain.NoteActive, Components: comps, CreatedAt: epoch, UpdatedAt: epoch}
	for _, n := range []store.Note{old, succ} {
		if err := store.SaveNote(dir, n); err != nil {
			t.Fatal(err)
		}
		putDoc(t, dir, "content/notes/"+n.ID+".md", "# "+n.Title+"\n")
	}
	return dir
}

func featureRefs(fs []Finding) []Finding {
	var out []Finding
	for _, f := range refToSuperseded(fs) {
		if f.Entity == "F-0001" {
			out = append(out, f)
		}
	}
	return out
}

// F-0550 crit. 11: a superseded glossary note gives one finding per line, with
// the line and the successor's title; a marked line is skipped.
func TestSupersededGlossaryPerLine(t *testing.T) {
	dir := supersededPair(t, true)
	writeLiveFeatureDoc(t, dir, "F-0001", "o Colaborador entra\nnada\nmais um colaborador e o N-0004\nhistórico: Colaborador <!-- lint:ok-superseded N-0004 -->\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := featureRefs(findings)
	if !slices.Equal(linesOf(got), []int{1, 3}) {
		t.Fatalf("lines = %v: %+v", linesOf(got), got)
	}
	want := `mentions N-0004 ("Colaborador"), which is superseded — use N-0003 ("Membro")`
	for _, f := range got {
		if f.Detail != want || Advisory(f.Rule) {
			t.Fatalf("finding = %+v, want detail %q, blocking", f, want)
		}
	}
}

// F-0550 crit. 11: a superseded note that is not a glossary term still gives
// one finding per document.
func TestSupersededPlainNoteOnePerDocument(t *testing.T) {
	dir := supersededPair(t, false)
	writeLiveFeatureDoc(t, dir, "F-0001", "o Colaborador entra\nmais um Colaborador\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := featureRefs(findings)
	if len(got) != 1 || got[0].Line != 0 {
		t.Fatalf("findings = %+v, want one without a line", got)
	}
}
