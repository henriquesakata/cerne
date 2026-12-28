package index

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0765 crit. 2: one query ranks the active notes by the bm25 of the index,
// the title weighing more and the first terms of the text alone being read.
func TestRankNotes(t *testing.T) {
	repoDir, now := t.TempDir(), time.Now()
	if err := store.InitLayout(repoDir, store.Project{Name: "P"}); err != nil {
		t.Fatal(err)
	}
	note := func(id, title, body string, state domain.NoteState) {
		t.Helper()
		if err := store.SaveNote(repoDir, store.Note{ID: id, Title: title, State: state, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
		writeContent(t, repoDir, "content/notes/"+id+".md", "# "+title+"\n\n"+body+"\n")
	}
	// A question of a note is not read by the ranking.
	if err := store.SaveNote(repoDir, store.Note{ID: "N-0005", Title: "Sem nada", State: domain.NoteActive, CreatedAt: now, Questions: []string{"estorno do cpf com máscara?"}}); err != nil {
		t.Fatal(err)
	}
	writeContent(t, repoDir, "content/notes/N-0005.md", "# Sem nada\n")
	filler := strings.Repeat("lorem ipsum dolor ", 200)
	note("N-0001", "Painel", "estorno cpf máscara "+filler, domain.NoteActive)
	note("N-0002", "Estorno do cpf", "curto", domain.NoteActive)
	note("N-0003", "Estorno antigo", "estorno", domain.NoteSuperseded)
	for i := 4; i < 16; i++ { // the base: the words of the text are rare in it
		note("N-00"+strconv.Itoa(10+i), "Sem nada", "outra coisa", domain.NoteActive)
	}
	dbPath := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	ids := func(query string, maxTerms int) []string {
		t.Helper()
		got, terms, err := RankNotes(dbPath, query, maxTerms)
		if err != nil {
			t.Fatal(err)
		}
		if len(terms) > maxTerms {
			t.Errorf("terms = %v", terms)
		}
		var out []string
		for i, n := range got {
			out = append(out, n.ID)
			if n.Score <= 0 || i > 0 && n.Score > got[i-1].Score {
				t.Errorf("scores of %v", got)
			}
		}
		return out
	}
	if got := ids("o estorno do cpf com máscara", 128); !slices.Equal(got, []string{"N-0002", "N-0001"}) {
		t.Errorf("ranked %v: a long note must not beat a short one on the subject", got)
	}
	var long []string
	for i := range 130 {
		long = append(long, "palavra"+strconv.Itoa(i))
	}
	if got := ids(strings.Join(long, " ")+" estorno", 128); got != nil {
		t.Errorf("past the cap = %v", got)
	}
	if got := ids("a o", 128); got != nil {
		t.Errorf("no term = %v", got)
	}
	if got, _, err := RankNotes(filepath.Join(t.TempDir(), "none.db"), "estorno", 128); err != nil || got != nil {
		t.Errorf("missing index: %v %v", got, err)
	}
}

// F-0765 crit. 2: the words of a text that a note holds, by word or stem.
func TestTermsIn(t *testing.T) {
	got := TermsIn("As máscaras do formulário", []string{"cpf", "máscara", "formulário", "formular"})
	if !slices.Equal(got, []string{"máscara", "formulário", "formular"}) {
		t.Errorf("TermsIn = %v", got)
	}
}
