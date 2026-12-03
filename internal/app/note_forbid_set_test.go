package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0550 crit. 4: SetNoteForbid replaces the whole list, clears it with an empty
// one, and refuses a superseded note, a non-glossary note and a bad word.
func TestSetNoteForbid(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	n := glossaryNote(t, repoDir, projDir, "Cobrança", "boleto")
	got, err := SetNoteForbid(repoDir, projDir, n.ID, []string{"fatura", "Duplicata"})
	if err != nil || !slices.Equal(got.Forbid, []string{"fatura", "Duplicata"}) {
		t.Fatalf("replace: %v (%v)", got.Forbid, err)
	}
	if got, err = SetNoteForbid(repoDir, projDir, n.ID, nil); err != nil || len(got.Forbid) != 0 {
		t.Fatalf("clear: %v (%v)", got.Forbid, err)
	}
	stored, _ := store.LoadNote(repoDir, n.ID)
	if len(stored.Forbid) != 0 {
		t.Fatalf("stored = %v", stored.Forbid)
	}
	if _, err = SetNoteForbid(repoDir, projDir, n.ID, []string{"pix"}); !errors.Is(err, domain.ErrForbidTooShort) {
		t.Fatalf("short: %v", err)
	}
	plain := mkTaggedNote(t, repoDir, projDir, nil, []string{"billing"})
	if _, err = SetNoteForbid(repoDir, projDir, plain.ID, []string{"boleto"}); !errors.Is(err, domain.ErrForbidNotGlossary) {
		t.Fatalf("non-glossary: %v", err)
	}
	if _, err = SetNoteForbid(repoDir, projDir, "N-9999", []string{"boleto"}); err == nil {
		t.Fatal("missing note accepted")
	}
	if _, err = TransitionNote(repoDir, projDir, n.ID, "", "aposentado"); err != nil {
		t.Fatal(err)
	}
	if _, err = SetNoteForbid(repoDir, projDir, n.ID, []string{"fatura"}); err == nil || !strings.Contains(err.Error(), "not active") {
		t.Fatalf("superseded: %v", err)
	}
	if after, _ := store.LoadNote(repoDir, n.ID); len(after.Forbid) != 0 {
		t.Fatalf("superseded note changed: %v", after.Forbid)
	}
}

// F-0550 crit. 16: the successor of a glossary note inherits forbid, minus the
// word equal to the new title.
func TestSupersedeGlossaryInheritsForbid(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	old := glossaryNote(t, repoDir, projDir, "Cobrança", "boleto", "fatura")
	_, succ, err := SupersedeNoteWithContent(repoDir, projDir, old.ID, "Fatura", "Corpo novo.\n", "", "troca de termo")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(succ.Forbid, []string{"boleto"}) {
		t.Fatalf("successor forbid = %v, want [boleto]", succ.Forbid)
	}
	stored, _ := store.LoadNote(repoDir, succ.ID)
	if !slices.Equal(stored.Forbid, []string{"boleto"}) {
		t.Fatalf("stored = %v", stored.Forbid)
	}
}

// F-0550 crit. 4: forbid on a note without glossary is refused in every case,
// an empty list (--clear) included.
func TestSetNoteForbidNonGlossaryEmpty(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	plain := mkTaggedNote(t, repoDir, projDir, nil, []string{"billing"})
	for _, words := range [][]string{nil, {}, {"boleto"}} {
		if _, err := SetNoteForbid(repoDir, projDir, plain.ID, words); !errors.Is(err, domain.ErrForbidNotGlossary) {
			t.Fatalf("words %v: err = %v", words, err)
		}
	}
}

// F-0550 crit. 4: an empty list (--clear) still goes through the collision
// check: a term that another active term forbids (state seeded through the
// store, which the guards would refuse) is not cleared silently.
func TestSetNoteForbidClearChecksCollisions(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, n := range []store.Note{
		{ID: "N-0060", Title: "Recibo", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"nota"}},
		{ID: "N-0061", Title: "Fatura", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"recibo"}},
	} {
		if err := store.SaveNote(repoDir, n); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
	if _, err := SetNoteForbid(repoDir, projDir, "N-0060", nil); !errors.Is(err, domain.ErrForbidOtherTerm) {
		t.Fatalf("clear on a colliding term: %v", err)
	}
}

// F-0550 crit. 3: a glossary successor is checked like a new term: its title
// against the words other terms forbid, and its inherited words against the
// other terms.
func TestSupersedeGlossaryCollisions(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	glossaryNote(t, repoDir, projDir, "Fatura", "recibo")
	old := glossaryNote(t, repoDir, projDir, "Cobrança", "boleto")
	_, _, err := SupersedeNoteWithContent(repoDir, projDir, old.ID, "Recibo", "Corpo.\n", "", "troca")
	if !errors.Is(err, domain.ErrForbidOtherTerm) || !strings.Contains(err.Error(), "Recibo") {
		t.Fatalf("title forbidden by another term: %v", err)
	}
	if got, _ := store.LoadNote(repoDir, old.ID); got.State != domain.NoteActive {
		t.Fatalf("refused supersede changed the note: %+v", got)
	}

	// An inherited word that is now another term (legacy data, written directly).
	legacy := store.Note{ID: "N-0050", Title: "Antigo", State: domain.NoteActive, Components: []string{"glossary"}, Forbid: []string{"Fatura"}}
	if err := store.SaveNote(repoDir, legacy); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	_, _, err = SupersedeNoteWithContent(repoDir, projDir, legacy.ID, "Novo", "Corpo.\n", "", "troca")
	if !errors.Is(err, domain.ErrForbidOtherTerm) || !strings.Contains(err.Error(), "Fatura") {
		t.Fatalf("inherited word that is a term: %v", err)
	}
}

// F-0550 crit. 17: retag refuses to drop glossary from a note with forbid, and
// refuses to add glossary to a note whose title another glossary note forbids.
func TestRetagGlossaryGuards(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	n := glossaryNote(t, repoDir, projDir, "Cobrança", "boleto")
	_, err := RetagNote(repoDir, projDir, n.ID, nil, []string{"billing"}, false, true, true)
	if !errors.Is(err, domain.ErrForbidNotGlossary) || !strings.Contains(err.Error(), "note forbid "+n.ID+" --clear") {
		t.Fatalf("drop glossary: %v", err)
	}
	if got, _ := store.LoadNote(repoDir, n.ID); !slices.Equal(got.Components, []string{"glossary"}) {
		t.Fatalf("components changed: %v", got.Components)
	}
	boleto, err := CreateNote(repoDir, projDir, "Boleto", "corpo", nil, nil, []string{"billing"}, nil, "", nil, false, true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = RetagNote(repoDir, projDir, boleto.ID, nil, []string{"glossary"}, false, true, true)
	if !errors.Is(err, domain.ErrForbidOtherTerm) || !strings.Contains(err.Error(), n.ID) {
		t.Fatalf("add glossary: %v", err)
	}
}
