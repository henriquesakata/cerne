package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func aboutNote(t *testing.T, repo string, n store.Note) {
	t.Helper()
	n.State, n.CreatedAt, n.UpdatedAt = domain.NoteActive, ccT0, ccT0
	if n.Title == "" {
		n.Title = n.ID
	}
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
}

// aboutCard saves card id in development with the documents given by name.
func aboutCard(t *testing.T, repo, id, parent, title string, comps []string, docs map[string]string) {
	t.Helper()
	if err := store.SaveFeature(repo, store.Feature{ID: id, Title: title, Parent: parent, Components: comps,
		State: domain.StateInDevelopment, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	for name, body := range docs {
		p := FeatureDocPath(repo, id, name+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# "+id+"\n\n## Problema\n\n"+body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0816 crit. 2, 3
func TestOffSubjectReadsWhatTheCardSays(t *testing.T) {
	repo := t.TempDir()
	aboutCard(t, repo, "E-0001", "", "Epic about gitlab", nil, map[string]string{"spec": "The épico speaks of bitbucket.", "plan": "Epic plan: trello."})
	aboutCard(t, repo, "F-0001", "E-0001", "Board for Linear", nil, map[string]string{
		"spec": "Sync with JÍRA cards.\n\n<!-- a model comment: asana -->\n\nThe jiraboard and [[N-0070|shortcut]].\n\n## Gauntlet\n\nBar: monday.\n\n## Depois\n\nAlso Confluence.",
		"plan": "Use the slack webhook.",
	})
	words := []string{"linear", "jira", "confluence", "slack", "gitlab", "bitbucket", "board",
		"asana", "shortcut", "monday", "trello", "jiraboar"}
	const inCard = 7 // the first ones deal with it
	ids := []string{}
	for i, w := range words {
		id := "N-" + []string{"0001", "0002", "0003", "0004", "0005", "0006", "0007", "0008", "0009", "0010", "0011", "0012"}[i]
		aboutNote(t, repo, store.Note{ID: id, When: []string{"about:" + w}})
		ids = append(ids, id)
	}
	card := func() []string { return []string{"F-0001"} }
	off := func(here string) []string { return slices.Sorted(maps.Keys(OffSubject(repo, ids, card, here))) }
	if got := off(""); !slices.Equal(got, ids[inCard:]) {
		t.Fatalf("off = %v, want %v", got, ids[inCard:])
	}
	// The path, the command or the prompt at hand also counts, whole.
	if got := off("docs/asana/Monday-trello.md"); !slices.Equal(got, []string{"N-0009", "N-0012"}) {
		t.Fatalf("with a path: %v", got)
	}
}

// F-0816 crit. 5
func TestOffSubjectShowsWhenInDoubt(t *testing.T) {
	repo := t.TempDir()
	aboutCard(t, repo, "F-0001", "", "Kanban", nil, nil)
	aboutCard(t, repo, "F-0002", "", "Jira sync", nil, nil)
	aboutNote(t, repo, store.Note{ID: "N-0001", When: []string{"edit:a", "about:jira"}})
	aboutNote(t, repo, store.Note{ID: "N-0002", When: []string{"about:jira"}, Informs: []string{"F-0001"}})
	aboutNote(t, repo, store.Note{ID: "N-0003", When: []string{"about:jira"}, Components: []string{domain.GlossaryComponent}})
	aboutNote(t, repo, store.Note{ID: "N-0004"})
	ids := []string{"N-0001", "N-0002", "N-0003", "N-0004"}
	cards := func(c ...string) func() []string { return func() []string { return c } }
	want := func(c func() []string, want ...string) {
		t.Helper()
		if got := slices.Sorted(maps.Keys(OffSubject(repo, ids, c, ""))); !slices.Equal(got, want) {
			t.Fatalf("off = %v, want %v", got, want)
		}
	}
	want(cards("F-0001"), "N-0001") // the linked and the glossary note stay
	want(cards("F-0001", "F-0002")) // one card of the work is enough
	want(cards())                   // no card
	want(cards("F-0404"))           // no such card
	want(cards("F-0001", "F-0404")) // one that cannot be read may be about it
	// A document that cannot be read is no text.
	if err := os.MkdirAll(FeatureDocPath(repo, "F-0001", "spec.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	want(cards("F-0001"))
}

// F-0816 crit. 13: with no about: note among the candidates the card is not read.
func TestOffSubjectReadsNoCardWithoutAbout(t *testing.T) {
	repo := t.TempDir()
	aboutNote(t, repo, store.Note{ID: "N-0001", When: []string{"edit:a"}})
	aboutNote(t, repo, store.Note{ID: "N-0002", When: []string{"about:jira"}})
	read := func() []string { t.Fatal("the card was read"); return nil }
	OffSubject(repo, []string{"N-0001"}, read, "")
	OffSubject(repo, []string{"N-0001", "N-0002"}, read, "a jira path")
}

// F-0816 crit. 4, 6
func TestTaskContextHoldsNotesOffSubject(t *testing.T) {
	cache, repo := t.TempDir(), t.TempDir()
	aboutCard(t, repo, "F-0001", "", "Kanban", []string{"c"}, map[string]string{"spec": "Drag in `src/a.go`."})
	aboutNote(t, repo, store.Note{ID: "N-0001", Components: []string{"c"}, When: []string{"about:jira"}})
	aboutNote(t, repo, store.Note{ID: "N-0002", When: []string{"edit:src/a.go", "about:jira"}})
	aboutNote(t, repo, store.Note{ID: "N-0003", When: []string{"about:jira"}, Informs: []string{"F-0001"}})
	aboutNote(t, repo, store.Note{ID: "N-0004", Components: []string{"c"}, When: []string{"about:kanban"}})
	cut := PackNoteCut(cache, repo, "F-0001", nil, ccAt(1))
	p, err := TaskContextCut(repo, "F-0001", 0, cut)
	if err != nil {
		t.Fatal(err)
	}
	if got := itemIDsOf(p); !slices.Equal(got, []string{"N-0003", "N-0004"}) {
		t.Fatalf("items = %v", got)
	}
	const line = "2 more by file or component wait for a card about their subject: cerne note list --when about\n"
	if p.Waiting != 2 || !strings.Contains(p.Text(), line) || len(p.LeftOut) != 0 {
		t.Fatalf("waiting %d, left %v:\n%s", p.Waiting, p.LeftOut, p.Text())
	}
	// --all comes as before.
	all, err := TaskContextCut(repo, "F-0001", 0, PackCut{All: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := itemIDsOf(all); len(got) != 4 || all.Waiting != 0 {
		t.Fatalf("all = %v, waiting %d", got, all.Waiting)
	}
}

func itemIDsOf(p TaskPack) []string {
	var ids []string
	for _, it := range p.Items {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	return ids
}

// F-0816 crit. 4, 7: what only the card's text picks gives its place to the
// next one, with no line.
func TestTaskContextSearchRingSkipsOffSubjectAndSubject(t *testing.T) {
	cache, repo := t.TempDir(), t.TempDir()
	aboutCard(t, repo, "F-0001", "", "Kanban", nil, nil)
	aboutNote(t, repo, store.Note{ID: "N-0001", When: []string{"about:jira"}})
	aboutNote(t, repo, store.Note{ID: "N-0002", When: []string{domain.TriggerSubject}})
	for _, id := range []string{"N-0003", "N-0004", "N-0005", "N-0006", "N-0007", "N-0008"} {
		aboutNote(t, repo, store.Note{ID: id})
	}
	old := rankByText
	t.Cleanup(func() { rankByText = old })
	rankByText = func(_, _ string, limit int) ([]string, error) {
		all := []string{"N-0001", "N-0002", "N-0003", "N-0004", "N-0005", "N-0006", "N-0007", "N-0008"}
		return all[:min(limit, len(all))], nil
	}
	p, err := TaskContextCut(repo, "F-0001", 0, PackNoteCut(cache, repo, "F-0001", nil, ccAt(1)))
	if err != nil {
		t.Fatal(err)
	}
	if got := itemIDsOf(p); !slices.Equal(got, []string{"N-0003", "N-0004", "N-0005", "N-0006", "N-0007"}) {
		t.Fatalf("items = %v", got)
	}
	if p.Waiting != 0 || strings.Contains(p.Text(), "about") {
		t.Fatalf("told what the text alone would bring:\n%s", p.Text())
	}
}

// F-0816 crit. 1: a glossary term shows up where it is used, so it takes no
// about:, and a refusal writes nothing.
func TestAboutRefusedOnAGlossaryTerm(t *testing.T) {
	repo := t.TempDir()
	aboutNote(t, repo, store.Note{ID: "N-0001", Components: []string{domain.GlossaryComponent}})
	for name, err := range map[string]error{
		"new": func() error {
			_, err := createNoteLocked(repo, noteInput{title: "Term", components: []string{domain.GlossaryComponent}, when: []string{"about:jira"}})
			return err
		}(),
		"when": checkAboutPlace([]string{domain.GlossaryComponent}, []string{"about:jira"}),
	} {
		if !errors.Is(err, domain.ErrTriggerAbout) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if notes, _ := store.LoadAllNotes(repo); len(notes) != 1 {
		t.Fatalf("wrote %d notes", len(notes))
	}
}

// F-0816 crit. 4, 7: having served a card like this one does not bring a note
// only for its subject, nor one off its subject.
func TestSimilarCardsSkipSubjectAndOffSubject(t *testing.T) {
	c := newSimilarFixture(t)
	c.notes("N-0011", "N-0012", "N-0013")
	for id, when := range map[string]string{"N-0011": domain.TriggerSubject, "N-0012": "about:jira"} {
		aboutNote(t, c.repo, store.Note{ID: id, Title: "Zzz " + id, When: []string{when}})
	}
	c.card("F-0001", domain.StateDone, "Boleto atrasado", lateSlip, "# r\n\n## Resultado\n\nSeguiu a N-0011, a N-0012 e a N-0013.\n")
	got, _ := c.ringD(PackNoteCut(t.TempDir(), c.repo, "F-0100", nil, ccAt(100)))
	if !slices.Equal(got, []string{"N-0013 served F-0001"}) {
		t.Fatalf("ring d = %q", got)
	}
}

// F-0816 crit. 1: a promotion tells that the subject stays behind; alone it
// brings the note nowhere, so it does not keep it in force here.
func TestPromotionTellsTheAboutItLeaves(t *testing.T) {
	p := promotion{repoDir: t.TempDir(), projDir: t.TempDir()}
	sent, keeps := p.warns(store.Note{ID: "N-0001", When: []string{"about:jira"}}, nil)
	if !slices.Equal(sent, []string{"trigger about:jira"}) || len(keeps) != 0 {
		t.Errorf("alone: %v, %v", sent, keeps)
	}
	if _, keeps = p.warns(store.Note{ID: "N-0001", When: []string{"edit:a", "about:jira"}}, nil); !slices.Equal(keeps, []string{"triggers"}) {
		t.Errorf("with a file: %v", keeps)
	}
}
