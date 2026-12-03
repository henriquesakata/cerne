package lint

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0550 crit. 7: a word that starts or ends in an accented letter is a whole
// word; a longer word that contains it is not.
func TestWordBoundaryUnicode(t *testing.T) {
	cases := []struct {
		word, text string
		want       bool
	}{
		{"você", "você chegou", true},
		{"você", "ele disse que você", true},
		{"você", "e você, então", true},
		{"você", "vocês", false},
		{"área", "área grande", true},
		{"área", "uma área.", true},
		{"área", "na área", true},
		{"área", "áreas", false},
		{"área", "subárea", false},
		{"ícone", "ícone azul", true},
		{"ícone", "o ícone", true},
		{"ícone", "ícones", false},
		{"área", "ÁREA", true},
		{"Área", "a área", true},
		{"boleto", "boleto_x", false},
		{"boleto", "1boleto", false},
		{"boleto", "(boleto)", true},
	}
	for _, c := range cases {
		if got := newUnicodeWord(c.word).match(c.text, foldKey(c.text)); got != c.want {
			t.Errorf("%q in %q = %v, want %v", c.word, c.text, got, c.want)
		}
	}
}

// F-0550 crit. 7: adjacent occurrences both count, and a failed check on one
// occurrence does not hide the next.
func TestWordBoundaryAdjacent(t *testing.T) {
	w := newUnicodeWord("boleto")
	got := w.rx.FindAllStringIndex("boleto boleto", -1)
	if len(got) != 2 {
		t.Fatalf("adjacent = %v, want 2", got)
	}
	got = w.rx.FindAllStringIndex("boletos boleto", -1)
	if len(got) != 1 || got[0][0] != 8 {
		t.Fatalf("after a longer word = %v, want one at 8", got)
	}
	if got := newUnicodeWord("área").rx.FindAllStringIndex("áreas área", -1); len(got) != 1 {
		t.Fatalf("accented after a longer word = %v", got)
	}
}

// F-0550 crit. 7: forbidden-term catches an accented forbidden word.
func TestForbiddenTermAccentedWord(t *testing.T) {
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	putGlossary(t, dir, "N-0001", "Cliente", "# Cliente\n", "usuário", "você")
	writeLiveFeatureDoc(t, dir, "F-0001", "O usuário clicou. Você viu? Os usuários não contam.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	var words []string
	for _, f := range forbidden(findings) {
		words = append(words, f.Detail[:strings.Index(f.Detail, " —")])
	}
	slices.Sort(words)
	if !slices.Equal(words, []string{`uses "usuário"`, `uses "você"`}) {
		t.Fatalf("findings = %v", words)
	}
}

// F-0550 crit. 11: a superseded glossary note titled "Área" (accented edge: the ASCII \b misses it) is flagged.
func TestSupersededGlossaryAccentedTerm(t *testing.T) {
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	old := store.Note{ID: "N-0001", Title: "Área", State: domain.NoteSuperseded, SupersededBy: "N-0002", Components: []string{"glossary"}, CreatedAt: epoch, UpdatedAt: epoch}
	succ := store.Note{ID: "N-0002", Title: "Operação", State: domain.NoteActive, Components: []string{"glossary"}, CreatedAt: epoch, UpdatedAt: epoch}
	for _, n := range []store.Note{old, succ} {
		if err := store.SaveNote(dir, n); err != nil {
			t.Fatal(err)
		}
		putDoc(t, dir, "content/notes/"+n.ID+".md", "# "+n.Title+"\n")
	}
	writeLiveFeatureDoc(t, dir, "F-0001", "Cada área é registrada.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	var hit bool
	for _, f := range refToSuperseded(findings) {
		hit = hit || (f.Entity == "F-0001" && strings.Contains(f.Detail, "N-0001") && strings.Contains(f.Detail, "use N-0002"))
	}
	if !hit {
		t.Fatalf("findings = %+v", findings)
	}
}
