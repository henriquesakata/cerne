package lint

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func glossaryPair(t *testing.T, oldTitle, newTitle, supersededBy string) string {
	t.Helper()
	dir := t.TempDir()
	if err := store.InitLayout(dir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	notes := []store.Note{{ID: "N-0001", Title: oldTitle, State: domain.NoteSuperseded, SupersededBy: supersededBy, Components: []string{"glossary"}, CreatedAt: epoch, UpdatedAt: epoch}}
	if newTitle != "" {
		notes = append(notes, store.Note{ID: "N-0002", Title: newTitle, State: domain.NoteActive, Components: []string{"glossary"}, CreatedAt: epoch, UpdatedAt: epoch})
	}
	for _, n := range notes {
		if err := store.SaveNote(dir, n); err != nil {
			t.Fatal(err)
		}
		putDoc(t, dir, "content/notes/"+n.ID+".md", "# "+n.Title+"\n")
	}
	return dir
}

// F-0550 crit. 11: a supersede that keeps the title (only the definition was
// rewritten) does not turn every use of the current term into a finding.
func TestSupersededGlossarySameTitleNoTitleNeedle(t *testing.T) {
	dir := glossaryPair(t, "Cobrança", "cobrança", "N-0002")
	writeLiveFeatureDoc(t, dir, "F-0001", "A cobrança vence hoje.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := featureRefs(findings); len(got) != 0 {
		t.Fatalf("findings = %+v", got)
	}
}

// F-0550 crit. 11: a retired glossary term (no successor) takes the generic
// needle: a short title is no needle, so prose is not flagged.
func TestRetiredGlossaryShortTermNotFlagged(t *testing.T) {
	dir := glossaryPair(t, "Pix", "", "")
	writeLiveFeatureDoc(t, dir, "F-0001", "Pagamos por pix.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := featureRefs(findings); len(got) != 0 {
		t.Fatalf("findings = %+v", got)
	}
}

// F-0550 crit. 11: with a different successor title the term is flagged per line.
func TestSupersededGlossaryDifferentTitleStillFlagged(t *testing.T) {
	dir := glossaryPair(t, "Pix", "Transferência", "N-0002")
	writeLiveFeatureDoc(t, dir, "F-0001", "Pagamos por pix.\nnada\nmais um Pix.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := linesOf(featureRefs(findings)); len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("lines = %v", got)
	}
}

// F-0550 crit. 11: the ASCII boundary of a non-glossary ref-to-superseded
// needle is pinned as it was (that defect is a separate bug).
func TestPlainNeedleKeepsAsciiBoundary(t *testing.T) {
	if newWord("área").match("a área nova", foldKey("a área nova")) {
		t.Fatal("the ASCII matcher gained Unicode boundaries")
	}
	if !newUnicodeWord("área").match("a área nova", foldKey("a área nova")) {
		t.Fatal("the Unicode matcher must match")
	}
}

// F-0550 crit. 7: a combining mark is part of the word: a decomposed "café" is
// not the word "cafe".
func TestWordBoundaryCombiningMark(t *testing.T) {
	decomposed := "café aberto"
	if newUnicodeWord("cafe").match(decomposed, foldKey(decomposed)) {
		t.Fatal(`"cafe" matched inside a decomposed "café"`)
	}
	if !newUnicodeWord("café").match(decomposed, foldKey(decomposed)) {
		t.Fatal(`the decomposed "café" must match itself`)
	}
}

// F-0550 crit. 8: a done feature's documents are not scanned.
func TestForbiddenTermSkipsDoneFeature(t *testing.T) {
	dir := glossaryDir(t)
	writeLiveFeatureDoc(t, dir, "F-0001", "limpo\n")
	if err := store.SaveFeature(dir, store.Feature{ID: "F-0002", Title: "Done", State: domain.StateDone, CreatedAt: epoch}); err != nil {
		t.Fatal(err)
	}
	putDoc(t, dir, "content/features/F-0002/spec.md", "O boleto antigo.\n")
	findings, err := Run(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := forbidden(findings); len(got) != 0 {
		t.Fatalf("findings = %+v", got)
	}
}

// F-0550 crit. 13: the control of the marker test: the same fixture with an
// ordinary component does fire component-note-only.
func TestOrdinaryComponentFiresNoteOnly(t *testing.T) {
	notes := []store.Note{{ID: "N-0001", State: domain.NoteActive, Components: []string{"x"}}}
	fired := false
	for _, f := range componentTagFindings(componentUses(nil, notes, nil, nil, nil, nil), notes) {
		fired = fired || f.Rule == RuleComponentNoteOnly
	}
	if !fired {
		t.Fatal("component-note-only did not fire for an ordinary component")
	}
}
