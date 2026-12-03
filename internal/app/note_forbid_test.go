package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func glossaryNote(t *testing.T, repoDir, projDir, title string, forbid ...string) store.Note {
	t.Helper()
	n, err := CreateNote(repoDir, projDir, title, "corpo", nil, nil, []string{"glossary"}, nil, "definição", forbid, false, true)
	if err != nil {
		t.Fatalf("CreateNote(%s): %v", title, err)
	}
	return n
}

// F-0550 crit. 1: a glossary note is born with the normalized forbid list.
func TestCreateNoteForbid(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	n := glossaryNote(t, repoDir, projDir, "Cobrança", " boleto ", "", "Boleto", "fatura")
	if !slices.Equal(n.Forbid, []string{"boleto", "fatura"}) {
		t.Fatalf("forbid = %v", n.Forbid)
	}
	got, err := store.LoadNote(repoDir, n.ID)
	if err != nil || !slices.Equal(got.Forbid, n.Forbid) {
		t.Fatalf("stored = %+v (%v)", got, err)
	}
}

// F-0550 crit. 2: forbid without the glossary component is refused, writing nothing.
func TestCreateNoteForbidNeedsGlossary(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	_, err := CreateNote(repoDir, projDir, "Cobrança", "corpo", nil, nil, []string{"billing"}, nil, "", []string{"boleto"}, false, true)
	if !errors.Is(err, domain.ErrForbidNotGlossary) || !strings.Contains(err.Error(), "glossary") {
		t.Fatalf("err = %v, want ErrForbidNotGlossary naming glossary", err)
	}
	if ns, _ := store.LoadAllNotes(repoDir); len(ns) != 0 {
		t.Fatalf("wrote %d notes", len(ns))
	}
}

// F-0550 crit. 3: a forbidden word that is another glossary term, or a new term
// another note forbids, is refused naming the word and the other note.
func TestCreateNoteForbidCollisions(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	other := glossaryNote(t, repoDir, projDir, "Fatura", "recibo")

	_, err := CreateNote(repoDir, projDir, "Cobrança", "corpo", nil, nil, []string{"glossary"}, nil, "", []string{"fatura"}, false, true)
	if !errors.Is(err, domain.ErrForbidOtherTerm) || !strings.Contains(err.Error(), other.ID) || !strings.Contains(err.Error(), "fatura") {
		t.Fatalf("forbid = other term: err = %v", err)
	}
	_, err = CreateNote(repoDir, projDir, "Recibo", "corpo", nil, nil, []string{"glossary"}, nil, "", nil, false, true)
	if !errors.Is(err, domain.ErrForbidOtherTerm) || !strings.Contains(err.Error(), other.ID) || !strings.Contains(err.Error(), "Recibo") {
		t.Fatalf("term = other's forbidden word: err = %v", err)
	}
	_, err = CreateNote(repoDir, projDir, "Cobrança", "corpo", nil, nil, []string{"glossary"}, nil, "", []string{"pix"}, false, true)
	if !errors.Is(err, domain.ErrForbidTooShort) {
		t.Fatalf("short word: err = %v", err)
	}
}
