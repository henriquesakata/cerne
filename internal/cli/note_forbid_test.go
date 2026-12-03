package cli

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func newTerm(t *testing.T, projDir, term, gist, forbid string) {
	t.Helper()
	out, err := execCerne(t, "note", "new", term, "--component", "glossary", "--gist", gist, "--forbid", forbid, "--dir", projDir)
	if err != nil {
		t.Fatalf("note new %s: %v\n%s", term, err, out)
	}
}

// F-0550 crit. 1: note new --forbid stores the normalized list.
func TestNoteNewForbid(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", " boleto , ,Boleto,fatura")
	n, err := store.LoadNote(repoDir, "N-0001")
	if err != nil || !slices.Equal(n.Forbid, []string{"boleto", "fatura"}) {
		t.Fatalf("forbid = %v (%v)", n.Forbid, err)
	}
}

// F-0550 crit. 2: --forbid without the glossary component is refused, writing nothing.
func TestNoteNewForbidNeedsGlossary(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	_, err := execCerne(t, "note", "new", "Cobrança", "--component", "billing", "--forbid", "boleto", "--dir", projDir)
	if !errors.Is(err, domain.ErrForbidNotGlossary) || !strings.Contains(err.Error(), "glossary") {
		t.Fatalf("err = %v", err)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("wrote %d note(s)", len(notes))
	}
}

// F-0550 crit. 3: a short word, the term itself and another note's term are refused.
func TestNoteNewForbidRefusals(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newTerm(t, projDir, "Fatura", "A cobrança emitida.", "recibo")
	cases := []struct {
		title, forbid string
		want          error
		mention       string
	}{
		{"Cobrança", "pix", domain.ErrForbidTooShort, "pix"},
		{"Cobrança", "cobrança", domain.ErrForbidIsTerm, "cobrança"},
		{"Cobrança", "fatura", domain.ErrForbidOtherTerm, "N-0001"},
		{"Recibo", "boleto", domain.ErrForbidOtherTerm, "N-0001"},
	}
	for _, c := range cases {
		_, err := execCerne(t, "note", "new", c.title, "--component", "glossary", "--forbid", c.forbid, "--dir", projDir)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.mention) {
			t.Fatalf("%s/%s: err = %v, want %v naming %s", c.title, c.forbid, err, c.want, c.mention)
		}
	}
}

// F-0550 crit. 4: note forbid replaces the list, --clear empties it, a
// superseded note is refused.
func TestNoteForbidCmd(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", "boleto")
	if out, err := execCerne(t, "note", "forbid", "N-0001", "fatura", "duplicata", "--dir", projDir); err != nil || !strings.Contains(out, "N-0001 forbid: fatura, duplicata") {
		t.Fatalf("replace: %v\n%s", err, out)
	}
	if n, _ := store.LoadNote(repoDir, "N-0001"); !slices.Equal(n.Forbid, []string{"fatura", "duplicata"}) {
		t.Fatalf("forbid = %v", n.Forbid)
	}
	if _, err := execCerne(t, "note", "forbid", "N-0001", "--dir", projDir); err == nil {
		t.Fatal("no words and no --clear accepted")
	}
	if _, err := execCerne(t, "note", "forbid", "N-0001", "pix", "--dir", projDir); !errors.Is(err, domain.ErrForbidTooShort) {
		t.Fatalf("short: %v", err)
	}
	if out, err := execCerne(t, "note", "forbid", "N-0001", "--clear", "--dir", projDir); err != nil || !strings.Contains(out, "no forbidden words") {
		t.Fatalf("clear: %v\n%s", err, out)
	}
	if n, _ := store.LoadNote(repoDir, "N-0001"); len(n.Forbid) != 0 {
		t.Fatalf("forbid = %v", n.Forbid)
	}
	if _, err := execCerne(t, "note", "retire", "N-0001", "--reason", "x", "--dir", projDir); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerne(t, "note", "forbid", "N-0001", "fatura", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "not active") {
		t.Fatalf("superseded: %v", err)
	}
}

// F-0550 crit. 5: note show prints the forbid line and --json carries the key.
func TestNoteShowForbid(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", "boleto,fatura")
	out, err := execCerne(t, "note", "show", "N-0001", "--dir", projDir)
	if err != nil || !strings.Contains(out, "\nforbid: boleto, fatura\n") {
		t.Fatalf("show: %v\n%s", err, out)
	}
	out, err = execCerne(t, "note", "list", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Notes []struct {
			Forbid []string `json:"forbid"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Notes) != 1 || !slices.Equal(got.Notes[0].Forbid, []string{"boleto", "fatura"}) {
		t.Fatalf("json: %v\n%s", err, out)
	}
}

// F-0550 crit. 6: note list --component glossary prints each gist on its line.
func TestNoteListGlossaryGist(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", "boleto")
	out, err := execCerne(t, "note", "list", "--component", "glossary", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Cobrança — Cobrar do cliente.") {
		t.Fatalf("list: %v\n%s", err, out)
	}
}

// F-0550 crit. 17: retag refuses to drop glossary from a note with forbid.
func TestNoteRetagGlossaryRefused(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newTerm(t, projDir, "Cobrança", "Cobrar do cliente.", "boleto")
	_, err := execCerne(t, "note", "retag", "N-0001", "--component", "billing", "--dir", projDir)
	if !errors.Is(err, domain.ErrForbidNotGlossary) || !strings.Contains(err.Error(), "note forbid N-0001 --clear") {
		t.Fatalf("err = %v", err)
	}
	if n, _ := store.LoadNote(repoDir, "N-0001"); !slices.Equal(n.Components, []string{"glossary"}) {
		t.Fatalf("components = %v", n.Components)
	}
}
