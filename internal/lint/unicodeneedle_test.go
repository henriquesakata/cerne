package lint

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// flaggedBy lists, sorted, the documents ref-to-superseded flags for a mention
// of the terminal entity id.
func flaggedBy(findings []Finding, id string) []string {
	var out []string
	for _, f := range refToSuperseded(findings) {
		if strings.Contains(f.Detail, id) {
			out = append(out, f.Entity)
		}
	}
	slices.Sort(out)
	return out
}

func saveNote(t *testing.T, dir string, n store.Note) {
	t.Helper()
	n.CreatedAt, n.UpdatedAt = epoch, epoch
	if err := store.SaveNote(dir, n); err != nil {
		t.Fatal(err)
	}
}

// B-0101: a superseded title that starts or ends in an accented letter is
// flagged at the start, middle and end of a sentence, one finding per document.
func TestRefToSupersededAccentedTitleEdges(t *testing.T) {
	dir := t.TempDir()
	if err := store.SaveFeature(dir, store.Feature{ID: "F-0090", Title: "Índice de busca", State: domain.StateSuperseded, SupersededBy: "F-0091", CreatedAt: epoch}); err != nil {
		t.Fatal(err)
	}
	saveNote(t, dir, store.Note{ID: "N-0090", Title: "Sessão com você", State: domain.NoteSuperseded, SupersededBy: "N-0091"})
	writeLiveFeatureDoc(t, dir, "F-0001", "Índice de busca é efêmero.\n")
	writeLiveFeatureDoc(t, dir, "F-0002", "O Índice de busca é efêmero.\n")
	writeLiveFeatureDoc(t, dir, "F-0003", "Ver o índice de busca.\n")
	writeLiveFeatureDoc(t, dir, "F-0004", "Sessão com você abre o dia.\n")
	writeLiveFeatureDoc(t, dir, "F-0005", "A sessão com você abre o dia.\n")
	writeLiveFeatureDoc(t, dir, "F-0006", "O dia abre na Sessão com você.\n")
	writeLiveFeatureDoc(t, dir, "F-0007", "Índice de busca, e de novo o Índice de busca.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := flaggedBy(findings, "F-0090"), []string{"F-0001", "F-0002", "F-0003", "F-0007"}; !slices.Equal(got, want) {
		t.Errorf("F-0090 flagged in %v, want %v", got, want)
	}
	if got, want := flaggedBy(findings, "N-0090"), []string{"F-0004", "F-0005", "F-0006"}; !slices.Equal(got, want) {
		t.Errorf("N-0090 flagged in %v, want %v", got, want)
	}
}

// B-0101: a larger word that contains the title is not a mention ("áreas"
// against "Área", "vocês" against "você").
func TestRefToSupersededAccentedTitleLargerWord(t *testing.T) {
	dir := t.TempDir()
	saveNote(t, dir, store.Note{ID: "N-0090", Title: "Área", State: domain.NoteSuperseded, SupersededBy: "N-0091"})
	saveNote(t, dir, store.Note{ID: "N-0092", Title: "Sessão com você", State: domain.NoteSuperseded, SupersededBy: "N-0093"})
	writeLiveFeatureDoc(t, dir, "F-0001", "As áreas novas.\n")
	writeLiveFeatureDoc(t, dir, "F-0002", "Na Área nova.\n")
	writeLiveFeatureDoc(t, dir, "F-0003", "A sessão com vocês abre o dia.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := flaggedBy(findings, "N-0090"); !slices.Equal(got, []string{"F-0002"}) {
		t.Errorf("N-0090 flagged in %v, want [F-0002]", got)
	}
	if got := flaggedBy(findings, "N-0092"); len(got) != 0 {
		t.Errorf("N-0092 flagged in %v, want none", got)
	}
}

// B-0101: a title whose edge is not a word rune ("C++") needs no boundary on
// that side, so it matches before a space or a period.
func TestRefToSupersededNonWordEdgeTitle(t *testing.T) {
	dir := t.TempDir()
	if err := store.SaveFeature(dir, store.Feature{ID: "F-0090", Title: "Suporte a C++", State: domain.StateSuperseded, CreatedAt: epoch}); err != nil {
		t.Fatal(err)
	}
	writeLiveFeatureDoc(t, dir, "F-0001", "O Suporte a C++ roda no build.\n")
	writeLiveFeatureDoc(t, dir, "F-0002", "O build tem suporte a C++.\n")
	writeLiveFeatureDoc(t, dir, "F-0003", "O build tem o Suporte a Cobol.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := flaggedBy(findings, "F-0090"); !slices.Equal(got, []string{"F-0001", "F-0002"}) {
		t.Errorf("F-0090 flagged in %v, want [F-0001 F-0002]", got)
	}
}

// B-0101: a historical alias and an imported identifier with an accented edge
// are flagged too.
func TestRefToSupersededAccentedAliasAndImported(t *testing.T) {
	dir := t.TempDir()
	if err := store.SaveHistorical(dir, store.Historical{
		ID: "H-0001", Name: "Busca", Aliases: []string{"Índice antigo"},
		SupersededBy: "Busca nova", Reason: "absorvido", State: domain.StateSuperseded, CreatedAt: epoch,
	}); err != nil {
		t.Fatal(err)
	}
	saveNote(t, dir, store.Note{ID: "N-0090", Title: "Nota legada", State: domain.NoteSuperseded})
	putDoc(t, dir, "content/notes/N-0090.md", "---\nimported_from: docs/notas/área-legada.md\n---\n# Nota legada\n")
	writeLiveFeatureDoc(t, dir, "F-0001", "O Índice antigo caiu.\n")
	writeLiveFeatureDoc(t, dir, "F-0002", "Veja área-legada.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := flaggedBy(findings, "H-0001"); !slices.Equal(got, []string{"F-0001"}) {
		t.Errorf("H-0001 flagged in %v, want [F-0001]", got)
	}
	if got := flaggedBy(findings, "N-0090"); !slices.Equal(got, []string{"F-0002"}) {
		t.Errorf("N-0090 flagged in %v, want [F-0002]", got)
	}
}

// B-0101: stale-decision counts a decision id with the same Unicode boundary
// as ref-to-superseded: an id glued to an accented letter is no mention.
func TestDecisionMentionUnicodeBoundary(t *testing.T) {
	text := "Segue a D-0001, não àD-0002 nem D-0003é; d-0004."
	var got []string
	for _, loc := range decisionMentionRx.FindAllStringIndex(text, -1) {
		got = append(got, strings.ToUpper(text[loc[0]:loc[1]]))
	}
	if want := []string{"D-0001", "D-0004"}; !slices.Equal(got, want) {
		t.Fatalf("mentions = %v, want %v", got, want)
	}
}
