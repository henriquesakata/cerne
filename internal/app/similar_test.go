package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// similarFixture is a backend whose card F-0100 asks about late payment slips,
// with cards about the same and about something else, and no index yet.
type similarFixture struct {
	t    *testing.T
	repo string
}

const lateSlip = "O boleto atrasado do cliente perde o desconto no vencimento."

func newSimilarFixture(t *testing.T) similarFixture {
	c := similarFixture{t, filepath.Join(t.TempDir(), "repo")}
	c.card("F-0100", domain.StateApproved, "Desconto do boleto", lateSlip, "")
	return c
}

func (c similarFixture) card(id string, st domain.FeatureState, title, problem, result string) {
	c.t.Helper()
	if err := store.SaveFeature(c.repo, store.Feature{ID: id, Title: title, State: st, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		c.t.Fatal(err)
	}
	dir := filepath.Join(c.repo, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	for name, body := range map[string]string{"spec": "# " + title + "\n\n## Problema\n\n" + problem + "\n", "result": result} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(body), 0o644); err != nil {
			c.t.Fatal(err)
		}
	}
}

// notes saves active notes that no text search would bring for F-0100.
func (c similarFixture) notes(ids ...string) {
	c.t.Helper()
	for _, id := range ids {
		if err := store.SaveNote(c.repo, store.Note{ID: id, Title: "Zzz " + id, State: domain.NoteActive, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			c.t.Fatal(err)
		}
	}
}

// ringD builds the index and gives the ring (d) of F-0100 as "note why".
func (c similarFixture) ringD(cut PackCut) (out []string, pack TaskPack) {
	c.t.Helper()
	if err := index.Rebuild(c.repo, project.IndexPathForRepo(c.repo), time.Time{}); err != nil {
		c.t.Fatal(err)
	}
	pack, err := TaskContextCut(c.repo, "F-0100", DefaultContextBudget, cut)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, it := range pack.Items {
		if it.Ring == "d" {
			out = append(out, strings.TrimSpace(it.ID+" "+strings.TrimSuffix(it.Why, ", a delivered card like this one")))
		}
	}
	return out, pack
}

// F-0800 crit. 6, 7, 8: which notes served a card, and which of them the
// package takes.
func TestNotesOfSimilarCards(t *testing.T) {
	c := newSimilarFixture(t)
	c.notes("N-0011", "N-0012", "N-0013", "N-0014", "N-0015", "N-0016", "N-0017", "N-0018", "N-0021", "N-0022", "N-0023", "N-0024", "N-0025", "N-0026", "N-0027", "N-0028", "N-0029", "N-0030")
	res := func(text string) string { return "# r\n\n## Resultado\n\n" + text + "\n" }
	// Cited in the result, and helped by the answer; the noise is out.
	c.card("F-0001", domain.StateDone, "Boleto atrasado", lateSlip, res("Seguiu a N-0011 e a [[N-0012]]; a [[plat:N-0018]] é de outra base."))
	answer(t, c.repo, "F-0001", 1, "N-0013", "N-0012")
	// It cites nine notes: only its answer teaches.
	c.card("F-0002", domain.StateDone, "Boleto vencido", "O boleto do cliente.", res("N-0021 N-0022 N-0023 N-0024 N-0025 N-0026 N-0027 N-0028 N-0029"))
	answer(t, c.repo, "F-0002", 2, "N-0014", "")
	c.card("F-0003", domain.StateInDevelopment, "Boleto atrasado", lateSlip, res("N-0015")) // not delivered
	c.card("F-0004", domain.StateDone, "Tela de login", "A senha expira.", res("N-0016"))   // nothing in common
	c.card("F-0100", domain.StateDone, "Desconto do boleto", lateSlip, res("N-0017"))       // the card itself
	if got, _ := c.ringD(PackCut{}); !slices.Equal(got, []string{"N-0011 served F-0001", "N-0013 served F-0001", "N-0014 served F-0002"}) {
		t.Fatalf("ring d = %q", got)
	}

	// In force, not in the package yet and no check's.
	if err := store.SaveNote(c.repo, store.Note{ID: "N-0013", Title: "Zzz", State: domain.NoteSuperseded, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	got, pack := c.ringD(PackCut{Covered: map[string]bool{"N-0011": true}})
	if !slices.Equal(got, []string{"N-0014 served F-0002"}) {
		t.Errorf("a covered or a retired note came: %q", got)
	}
	got, pack = c.ringD(PackCut{All: true})
	if !slices.Equal(got, []string{"N-0011 served F-0001", "N-0014 served F-0002"}) {
		t.Errorf("--all: ring d = %q", got)
	}
	const why = "served F-0001, a delivered card like this one"
	raw, _ := json.Marshal(pack)
	if !strings.Contains(pack.Text(), "[d] N-0011  note  Zzz N-0011  · "+why+"\n") || !strings.Contains(string(raw), `"why":"`+why+`"`) {
		t.Errorf("the package does not say whom the note served:\n%s\n%s", pack.Text(), raw)
	}
}

// F-0800 crit. 1, 8: a delivered epic teaches its notes, and a note with a
// trigger may come from a similar card.
func TestSimilarCardsCountEpicsAndTriggers(t *testing.T) {
	c := newSimilarFixture(t)
	c.card("E-0001", domain.StateDone, "Boleto atrasado", lateSlip, "# r\n\n## Resultado\n\nN-0011\n")
	if err := store.SaveFeature(c.repo, store.Feature{ID: "F-0002", Title: "Filho", Parent: "E-0001", State: domain.StateDone, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNote(c.repo, store.Note{ID: "N-0011", Title: "Zzz", State: domain.NoteActive, When: []string{"bash:go test"}, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.ringD(PackCut{}); !slices.Equal(got, []string{"N-0011 served E-0001"}) {
		t.Errorf("ring d = %q", got)
	}
}

// F-0800 crit. 3, 6, 10: the text fills what similar cards leave, runs only
// then, and is all there is without an index that has the cards.
func TestTextFillsRingD(t *testing.T) {
	old := rankByText
	t.Cleanup(func() { rankByText = old })
	searches := 0
	rankByText = func(dbPath, query string, limit int) ([]string, error) {
		searches++
		return old(dbPath, query, limit)
	}
	c := newSimilarFixture(t)
	c.notes("N-0011", "N-0012", "N-0013", "N-0014", "N-0015", "N-0016")
	if err := store.SaveNote(c.repo, store.Note{ID: "N-0050", Title: "Boleto com desconto", State: domain.NoteActive, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	c.card("F-0001", domain.StateDone, "Boleto atrasado", lateSlip, "# r\n\n## Resultado\n\nN-0011 N-0012\n")
	if got, _ := c.ringD(PackCut{}); !slices.Equal(got, []string{"N-0011 served F-0001", "N-0012 served F-0001", "N-0050"}) || searches != 1 {
		t.Errorf("ring d = %q after %d searches", got, searches)
	}
	c.card("F-0001", domain.StateDone, "Boleto atrasado", lateSlip, "# r\n\n## Resultado\n\nN-0011 N-0012 N-0013 N-0014 N-0015 N-0016\n")
	if got, _ := c.ringD(PackCut{}); len(got) != contentRing || slices.Contains(got, "N-0050") || searches != 1 {
		t.Errorf("full ring d = %q after %d searches", got, searches)
	}
	db := project.IndexPathForRepo(c.repo)
	execSQL(t, db, `INSERT OR REPLACE INTO meta (key, value) VALUES ('indexed_head', 'later')`)
	pack, err := TaskContext(c.repo, "F-0100", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(pack.Items); n != 1 || pack.Items[0].ID != "N-0050" || pack.Items[0].Why != "" {
		t.Errorf("with an index another cerne wrote to: %+v", pack.Items)
	}
}

// F-0800 crit. 6: what counts as a word and as a citation.
func TestSimilarWordsAndServedNotes(t *testing.T) {
	spec := "# x\n\n## Problema\n\nAção de R$ 10 no F-0001 e na [[N-0002]], às 3h: ação_nova.\n\n## Objetivo\n\nfora\n"
	if got := similarWords("Um Título", spec); !slices.Equal(got, []string{"acao", "acao_nova", "titulo"}) {
		t.Errorf("words = %q", got)
	}
	long := "# x\n\n## Problem\n\n" + strings.Repeat("é", similarProblemMax) + " depois\n"
	if got := similarWords("t", long); slices.Contains(got, "depois") {
		t.Errorf("a word past the cut counts")
	}
	result := "# r\n\nn-0007 e N-0008.\n\n## Custo\n\nN-0099\n"
	if got := servedNotes(map[string]string{"spec": "N-0008", "result": result}, noteAnswer{helped: []string{"N-0009"}, noise: []string{"N-0007"}}); !slices.Equal(got, []string{"N-0008", "N-0009"}) {
		t.Errorf("served = %q", got)
	}
}

// F-0800 crit. 9: the notes of similar cards change ring (d) alone: the other
// rings and the index of the binding point are the ones of an index without them.
func TestSimilarCardsChangeOnlyRingD(t *testing.T) {
	repo := contextFixture(t)
	db := project.IndexPathForRepo(repo)
	if err := index.Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	look := func() (others, d []ContextItem, bind []ContextItem) {
		t.Helper()
		pack, err := TaskContext(repo, "T-0002", 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range pack.Items {
			if it.Ring == "d" {
				d = append(d, it)
			} else {
				others = append(others, it)
			}
		}
		if bind, err = TaskIndex(repo, "T-0002", nil); err != nil {
			t.Fatal(err)
		}
		return others, d, bind
	}
	execSQL(t, db, `UPDATE similar_cards SET served = 'N-0001 N-0007 N-0012 N-0020', size = 1`)
	execSQL(t, db, `INSERT OR REPLACE INTO similar_words (word, cards) SELECT 'package', id FROM similar_cards`)
	others, d, bind := look()
	if !slices.ContainsFunc(d, func(it ContextItem) bool { return it.Why != "" }) {
		t.Fatalf("fixture: no note of a similar card in ring d: %+v", d)
	}
	execSQL(t, db, `INSERT OR REPLACE INTO meta (key, value) VALUES ('indexed_head', 'later')`)
	wantOthers, _, wantBind := look()
	if !reflect.DeepEqual(others, wantOthers) || !reflect.DeepEqual(bind, wantBind) {
		t.Errorf("other rings\n%+v\nwant\n%+v\nbinding\n%+v\nwant\n%+v", others, wantOthers, bind, wantBind)
	}
}

// F-0819 crit. 9: in ring (d) a covered note takes a place of the text, which
// it then leaves empty, and none among the ones that served a similar card.
func TestCoveredNotesInRingD(t *testing.T) {
	ids := []string{"N-0101", "N-0102", "N-0103", "N-0104", "N-0105", "N-0106", "N-0107", "N-0108"}
	covered := PackCut{Covered: map[string]bool{"N-0101": true, "N-0102": true}}

	c := newSimilarFixture(t)
	for _, id := range ids {
		if err := store.SaveNote(c.repo, store.Note{ID: id, Title: "Desconto do boleto " + id, State: domain.NoteActive, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := c.ringD(covered); !slices.Equal(got, ids[2:5]) {
		t.Errorf("by text: %q, want %q", got, ids[2:5])
	}
	// Nor does noise take it out of its place when it holds in every card.
	if err := store.SaveNote(c.repo, store.Note{ID: "N-0101", Title: "Desconto do boleto N-0101", State: domain.NoteActive, When: []string{domain.TriggerAlways}, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
		t.Fatal(err)
	}
	for i, card := range []string{"F-0011", "F-0012"} {
		c.card(card, domain.StateDone, "Outro assunto", "Nada em comum.", "")
		answer(t, c.repo, card, i+1, "", "N-0101")
	}
	judged := PackNoteCut(filepath.Dir(c.repo), c.repo, "F-0100", nil, ccAt(1000))
	judged.Covered = covered.Covered
	if got, _ := c.ringD(judged); !slices.Equal(got, ids[2:5]) {
		t.Errorf("by text, an always note called noise: %q, want %q", got, ids[2:5])
	}

	c = newSimilarFixture(t)
	c.notes(ids...)
	c.card("F-0001", domain.StateDone, "Boleto atrasado", lateSlip, "")
	answer(t, c.repo, "F-0001", 1, strings.Join(ids, ","), "")
	got, _ := c.ringD(covered)
	want := []string{"N-0103 served F-0001", "N-0104 served F-0001", "N-0105 served F-0001", "N-0106 served F-0001", "N-0107 served F-0001"}
	if !slices.Equal(got, want) {
		t.Errorf("served: %q, want %q", got, want)
	}
}
