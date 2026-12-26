package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func mergeFixture(t *testing.T) (repoDir, projDir, origin string, a, b, c store.Note) {
	t.Helper()
	repoDir, projDir, origin = newFeatureBackend(t)
	mk := func(title string, informs, facets, comps, when []string) store.Note {
		n, err := CreateNote(repoDir, projDir, title, "corpo "+title, informs, facets, comps, when, "gist "+title, nil, false, false)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	x := mk("Alvo informado", nil, nil, nil, nil)
	a = mk("Gate remoto exige procuração", []string{x.ID}, []string{"process"}, []string{"gates"}, []string{"edit:internal/app/**"})
	b = mk("Cache de índice reconstruído", []string{x.ID}, []string{"code"}, []string{"gates", "hooks"}, []string{"edit:internal/cli/**"})
	c = mk("Fila de entrega da interface", nil, []string{"process"}, []string{"queue"}, []string{"edit:internal/app/**"})
	return
}

func mustNote(t *testing.T, repoDir, projDir, title string) store.Note {
	t.Helper()
	n, err := CreateNote(repoDir, projDir, title, "c", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0574 crit. 1, 2, 4 (E-0009 crit. 4): three notes become one, in one commit, with the union
// of the tags and the history pointing at the successor.
func TestMergeNotes(t *testing.T) {
	repoDir, projDir, origin, a, b, c := mergeFixture(t)
	before := commitCount(t, origin)
	outs, succ, err := MergeNotes(repoDir, projDir, []string{a.ID, b.ID, c.ID}, "Gate remoto", "# Ignorado\n\nCorpo fundido.\n", "", "mesmo assunto", false)
	if err != nil {
		t.Fatalf("MergeNotes: %v", err)
	}
	if len(outs) != 3 || succ.Title != "Gate remoto" || succ.State != domain.NoteActive || succ.Gist != "" {
		t.Fatalf("outs=%+v succ=%+v", outs, succ)
	}
	if len(succ.Facets) != 2 || len(succ.Components) != 3 || len(succ.When) != 2 || len(succ.Informs) != 1 {
		t.Fatalf("union wrong: %+v", succ)
	}
	for _, n := range []store.Note{a, b, c} {
		g, err := store.LoadNote(repoDir, n.ID)
		if err != nil || g.State != domain.NoteSuperseded || g.SupersededBy != succ.ID || g.Reason != "mesmo assunto" {
			t.Fatalf("%s = %+v (%v)", n.ID, g, err)
		}
	}
	if got := commitCount(t, origin); got != before+1 {
		t.Fatalf("commits = %d, want %d", got, before+1)
	}
	// the title falls back to the body's heading
	_, s2, err := MergeNotes(repoDir, projDir, []string{succ.ID, mustNote(t, repoDir, projDir, "Outra nota solta sobre mapas").ID}, "", "# Cabeçalho do corpo\n\nx\n", "", "r", false)
	if err != nil || s2.Title != "Cabeçalho do corpo" {
		t.Fatalf("heading title: %+v %v", s2, err)
	}
}

// F-0574 crit. 2: forbidden words union, and a glossary old note makes the new one glossary.
func TestMergeNotesGlossaryForbid(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	a := glossaryNote(t, repoDir, projDir, "Cobrança", "boleto")
	b := glossaryNote(t, repoDir, projDir, "Pagamento devido", "fatura", "boleto")
	_, succ, err := MergeNotes(repoDir, projDir, []string{a.ID, b.ID}, "Cobrança devida", "corpo\n", "", "mesmo termo", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(succ.Forbid) != 2 || !slices.Contains(succ.Components, domain.GlossaryComponent) {
		t.Fatalf("succ = %+v", succ)
	}
}

// F-0574 crit. 3: live references and active decisions informing an old note
// inform the successor too.
func TestMergeNotesCarriesSources(t *testing.T) {
	repoDir, projDir, _, a, b, c := mergeFixture(t)
	ref, err := CreateExternalReference(repoDir, projDir, "Fonte", "https://example.com/x", "conteúdo", []string{b.ID}, nil, nil, false, true)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := CreateDecision(repoDir, projDir, "Decisão sobre o gate", "corpo", []string{a.ID}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	_, succ, err := MergeNotes(repoDir, projDir, []string{a.ID, b.ID, c.ID}, "Gate remoto", "corpo\n", "", "r", false)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := store.LoadReference(repoDir, ref.ID)
	d, _ := store.LoadDecision(repoDir, dec.ID)
	if !slices.Contains(r.Informs, succ.ID) || !slices.Contains(d.Informs, succ.ID) {
		t.Fatalf("ref %v dec %v lack %s", r.Informs, d.Informs, succ.ID)
	}
}

// F-0574 crit. 5: refusals write nothing.
func TestMergeNotesRefusals(t *testing.T) {
	repoDir, projDir, origin, a, b, _ := mergeFixture(t)
	gone := mustNote(t, repoDir, projDir, "Nota aposentada de teste")
	if _, err := TransitionNote(repoDir, projDir, gone.ID, "", "x"); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		ids          []string
		body, reason string
		want         string
	}{
		"missing":   {[]string{a.ID, "N-9999"}, "c", "r", "not found"},
		"inactive":  {[]string{a.ID, gone.ID}, "c", "r", "not active"},
		"one":       {[]string{a.ID}, "c", "r", "at least two"},
		"repeated":  {[]string{a.ID, a.ID}, "c", "r", "twice"},
		"no body":   {[]string{a.ID, b.ID}, " ", "r", "body"},
		"no reason": {[]string{a.ID, b.ID}, "c", " ", "--reason"},
	}
	before := commitCount(t, origin)
	for name, tc := range cases {
		_, _, err := MergeNotes(repoDir, projDir, tc.ids, "T novo", tc.body, "", tc.reason, false)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
	// the duplicate guard refuses a live similar note outside the merge
	_, _, err := MergeNotes(repoDir, projDir, []string{a.ID, b.ID}, "Fila de entrega da interface", "c", "", "r", false)
	if !errors.Is(err, ErrSimilarExists) {
		t.Errorf("dup guard: %v", err)
	}
	if got := commitCount(t, origin); got != before {
		t.Fatalf("commits = %d, want %d", got, before)
	}
	if st, _ := store.LoadNote(repoDir, a.ID); st.State != domain.NoteActive {
		t.Fatalf("a = %s", st.State)
	}
}

// F-0574 crit. 5: the old notes stay out of the duplicate comparison.
func TestMergeNotesKeepsOldTitle(t *testing.T) {
	repoDir, projDir, _, a, b, _ := mergeFixture(t)
	if _, _, err := MergeNotes(repoDir, projDir, []string{a.ID, b.ID}, a.Title, "c", "", "r", false); err != nil {
		t.Fatalf("title of an old note refused: %v", err)
	}
}

// F-0748 crit. 1: a note is born or set with always or subject, subject beside
// another condition writes nothing, and a merge or a supersede never joins them.
func TestNoteWhenAlwaysAndSubject(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "human")
	repoDir, projDir, origin := newFeatureBackend(t)
	mk := func(title string, when ...string) store.Note {
		n, err := CreateNote(repoDir, projDir, title, "c", nil, nil, nil, when, "", nil, false, false)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a, b := mk("Gate remoto exige procuração", "subject"), mk("Cache de índice reconstruído", "edit:a/**")
	c := mk("Fila de entrega da interface", "bash:git tag")
	if !slices.Equal(a.When, []string{"subject"}) {
		t.Fatalf("born with %q", a.When)
	}
	if got, err := SetNoteWhen(repoDir, projDir, c.ID, []string{"always", "bash:git tag"}); err != nil || !slices.Equal(got.When, []string{"always", "bash:git tag"}) {
		t.Fatalf("set: %q, %v", got.When, err)
	}
	before := commitCount(t, origin)
	if _, err := SetNoteWhen(repoDir, projDir, c.ID, []string{"subject", "bash:x"}); !errors.Is(err, domain.ErrTriggerSubject) {
		t.Fatalf("subject beside another: %v", err)
	}
	if got := commitCount(t, origin); got != before {
		t.Fatalf("a refusal committed")
	}
	_, succ, err := MergeNotes(repoDir, projDir, []string{a.ID, b.ID}, "Tudo junto", "corpo", "", "r", false)
	if err != nil || !slices.Equal(succ.When, []string{"edit:a/**"}) {
		t.Fatalf("merge: %q, %v", succ.When, err)
	}
	d := mk("Mapa de rotas do servidor", "subject")
	_, s2, err := SupersedeNoteWithContent(repoDir, projDir, d.ID, "", "novo corpo", "", "r")
	if err != nil || !slices.Equal(s2.When, []string{"subject"}) {
		t.Fatalf("supersede: %q, %v", s2.When, err)
	}
}
