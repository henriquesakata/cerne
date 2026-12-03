package app

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0530 crit. 5: superseding a note with new content creates the successor
// and supersedes the old note by it in one commit. The successor keeps the old
// title (none given, no heading), inherits facets, components, informs and
// when but not the gist; the dup guard ignores the note being superseded.
func TestSupersedeNoteWithContent(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	target, err := CreateNote(repoDir, projDir, "Alvo informado pela nota", "corpo", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	old, err := CreateNote(repoDir, projDir, "Gate remoto exige procuração", "corpo antigo", []string{target.ID},
		[]string{"process"}, []string{"gates"}, []string{"edit:internal/app/**"}, "o gist antigo", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	before := commitCount(t, origin)

	out, succ, err := SupersedeNoteWithContent(repoDir, projDir, old.ID, "", "Corpo corrigido.\n", "", "corrigida")
	if err != nil {
		t.Fatalf("SupersedeNoteWithContent: %v", err)
	}
	if out.ID != old.ID || out.From != domain.NoteActive || out.To != domain.NoteSuperseded {
		t.Fatalf("outcome = %+v", out)
	}
	if succ.Title != old.Title || succ.State != domain.NoteActive {
		t.Fatalf("successor = %+v, want the old title, active", succ)
	}
	if !slices.Equal(succ.Facets, old.Facets) || !slices.Equal(succ.Components, old.Components) ||
		!slices.Equal(succ.Informs, old.Informs) || !slices.Equal(succ.When, old.When) {
		t.Fatalf("successor tags = %+v, want the old note's %+v", succ, old)
	}
	if succ.Gist != "" {
		t.Fatalf("successor gist = %q, want none (the old gist describes the old body)", succ.Gist)
	}
	body, err := store.LoadNoteContent(repoDir, succ.ID)
	if err != nil || !strings.HasSuffix(body, "\n\nCorpo corrigido.\n") {
		t.Fatalf("successor body = %q (%v)", body, err)
	}
	gone, err := store.LoadNote(repoDir, old.ID)
	if err != nil || gone.State != domain.NoteSuperseded || gone.SupersededBy != succ.ID || gone.Reason != "corrigida" {
		t.Fatalf("old note = %+v (%v), want superseded by %s", gone, err, succ.ID)
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	last := evs[len(evs)-2:]
	if last[0].Type != "note.created" || last[0].EntityID != succ.ID || last[1].Type != "note.superseded" ||
		last[1].EntityID != old.ID || last[1].Payload["by"] != succ.ID {
		t.Fatalf("last events = %+v", last)
	}
	if n := commitCount(t, origin); n != before+1 {
		t.Fatalf("origin commits = %d, want %d (one commit for both)", n, before+1)
	}
}

// F-0530 crit. 5: the successor's title comes from title, else from the body's
// "# " heading.
func TestSupersedeNoteWithContentTitle(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	a, err := CreateNote(repoDir, projDir, "Primeira forma do aprendizado", "c", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := CreateNote(repoDir, projDir, "Segunda versão de outro tema", "c", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, s, err := SupersedeNoteWithContent(repoDir, projDir, a.ID, "", "# Título vindo do corpo\n\ntexto", "", "r"); err != nil || s.Title != "Título vindo do corpo" {
		t.Fatalf("heading title: %+v %v", s, err)
	}
	if _, s, err := SupersedeNoteWithContent(repoDir, projDir, b.ID, "Título explícito novo", "# Outro\n\ntexto", "", "r"); err != nil || s.Title != "Título explícito novo" {
		t.Fatalf("explicit title: %+v %v", s, err)
	}
}

// F-0530 crit. 5: gist sets the successor's one line, normalized as note new
// normalizes it; the old note's gist is never carried over.
func TestSupersedeNoteWithContentGist(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	old, err := CreateNote(repoDir, projDir, "Gate remoto exige procuração", "c", nil, nil, nil, nil, "o gist antigo", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	_, succ, err := SupersedeNoteWithContent(repoDir, projDir, old.ID, "", "corpo corrigido", "  peça a  procuração\nantes ", "r")
	if err != nil {
		t.Fatalf("SupersedeNoteWithContent: %v", err)
	}
	if succ.Gist != "peça a procuração antes" {
		t.Fatalf("successor gist = %q, want the normalized one", succ.Gist)
	}
	if n, _ := store.LoadNote(repoDir, succ.ID); n.Gist != "peça a procuração antes" {
		t.Fatalf("stored gist = %q", n.Gist)
	}
}

// F-0530 crit. 6: another live note with a similar title still refuses the
// successor; an empty body, an empty reason, an unknown or superseded note
// refuse too, and nothing is written.
func TestSupersedeNoteWithContentRefusals(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	old, err := CreateNote(repoDir, projDir, "Cache derivado se reconstrói", "c", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	other, err := CreateNote(repoDir, projDir, "Índice de busca é efêmero", "c", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	retired, err := CreateNote(repoDir, projDir, "Nota já aposentada antes", "c", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := TransitionNote(repoDir, projDir, retired.ID, "", "velha"); err != nil {
		t.Fatal(err)
	}
	before := commitCount(t, origin)
	for _, c := range []struct {
		name, id, title, body, gist, reason string
		is                                  error
	}{
		{"similar live note", old.ID, other.Title, "novo corpo", "", "r", ErrSimilarExists},
		{"empty body", old.ID, "", "  \n", "", "r", nil},
		{"empty reason", old.ID, "", "novo corpo", "", " ", nil},
		{"unknown note", "N-0999", "", "novo corpo", "", "r", nil},
		{"superseded note", retired.ID, "", "novo corpo", "", "r", nil},
		{"gist over the cap", old.ID, "", "novo corpo", strings.Repeat("g", domain.GistMax+1), "r", domain.ErrGistTooLong},
	} {
		_, _, err := SupersedeNoteWithContent(repoDir, projDir, c.id, c.title, c.body, c.gist, c.reason)
		if err == nil || (c.is != nil && !errors.Is(err, c.is)) {
			t.Errorf("%s: err = %v, want a refusal (%v)", c.name, err, c.is)
		}
	}
	if commitCount(t, origin) != before {
		t.Fatal("a refusal moved the origin")
	}
	if n, _ := store.LoadNote(repoDir, old.ID); n.State != domain.NoteActive {
		t.Fatalf("old note = %+v, want still active", n)
	}
	if _, err := os.Stat(NoteDocPath(repoDir, "N-0004")); !os.IsNotExist(err) {
		t.Fatalf("a refused successor left its body behind: %v", err)
	}
}
