package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	textOne  = "1 note only shares words with this card, and such notes rarely serve: not listed (--all lists it)\n"
	textFive = "5 notes only share words with this card, and such notes rarely serve: not listed (--all lists them)\n"
)

// textRepo is contextFixture, whose N-0009 only the text of T-0002 brings,
// with extra notes more like it and a glossary term the card uses.
func textRepo(t *testing.T, extra int) string {
	t.Helper()
	repo := contextFixture(t)
	for i := range extra {
		saveTextNote(t, repo, store.Note{ID: fmt.Sprintf("N-%04d", 101+i), Title: fmt.Sprintf("The package gathers from the search index, case %d", i)})
	}
	saveTextNote(t, repo, store.Note{ID: "N-0200", Title: "plan", Components: []string{domain.GlossaryComponent}})
	rebuildText(t, repo)
	return repo
}

func saveTextNote(t *testing.T, repo string, n store.Note) {
	t.Helper()
	n.State, n.CreatedAt = domain.NoteActive, time.Now().UTC()
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
}

func rebuildText(t *testing.T, repo string) {
	t.Helper()
	if err := index.Rebuild(repo, filepath.Join(filepath.Dir(repo), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func textPacks(t *testing.T, repo string, budget int) (all, cut TaskPack) {
	t.Helper()
	all, err := TaskContext(repo, "T-0002", budget)
	if err != nil {
		t.Fatal(err)
	}
	if cut, err = TaskContextCut(repo, "T-0002", budget, PackCut{SkipTextOnly: true}); err != nil {
		t.Fatal(err)
	}
	return all, cut
}

func otherRings(items []ContextItem) []ContextItem {
	return slices.DeleteFunc(slices.Clone(items), func(it ContextItem) bool { return it.Ring == "d" })
}

func textField(t *testing.T, p TaskPack) bool {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(raw), `"text_left_out"`)
}

// F-0792 crit. 3, 4, 5, 6: the default package counts the notes only the text
// brings and says how to get them; the others are the same, in the same order.
func TestContextPackCountsTheTextNotes(t *testing.T) {
	for _, c := range []struct {
		name        string
		extra, want int
		line        string
	}{{"five", 6, 5, textFive}, {"one", 0, 1, textOne}} {
		t.Run(c.name, func(t *testing.T) {
			all, cut := textPacks(t, textRepo(t, c.extra), DefaultContextBudget)
			if n := len(all.Items) - len(otherRings(all.Items)); n != c.want || all.TextLeftOut != 0 || textField(t, all) || strings.Contains(all.Text(), "shares words") || strings.Contains(all.Text(), "share words") {
				t.Fatalf("without the cut: %d in (d), field %d\n%s", n, all.TextLeftOut, all.Text())
			}
			if !reflect.DeepEqual(cut.Items, otherRings(all.Items)) {
				t.Fatalf("items = %v, want %v", ringIDs(cut.Items), ringIDs(otherRings(all.Items)))
			}
			if cut.TextLeftOut != c.want || !textField(t, cut) || !strings.Contains(cut.Text(), c.line) {
				t.Fatalf("field %d, want %d and the line:\n%s", cut.TextLeftOut, c.want, cut.Text())
			}
		})
	}
}

// F-0792 crit. 5: no note by text, no line and no field.
func TestContextPackWithNoTextNote(t *testing.T) {
	repo := textRepo(t, 0)
	if err := store.SaveNote(repo, store.Note{ID: "N-0009", Title: "Note N-0009", State: domain.NoteSuperseded}); err != nil {
		t.Fatal(err)
	}
	rebuildText(t, repo)
	_, cut := textPacks(t, repo, DefaultContextBudget)
	if cut.TextLeftOut != 0 || textField(t, cut) || strings.Contains(cut.Text(), "words with this card") {
		t.Fatalf("field %d:\n%s", cut.TextLeftOut, cut.Text())
	}
}

// F-0792 crit. 4, 5: a covered note is in the covered count, not in this one:
// the count is what --all brings in the block.
func TestContextPackTextCountLeavesOutCovered(t *testing.T) {
	repo := textRepo(t, 6)
	all, _ := textPacks(t, repo, DefaultContextBudget)
	i := slices.IndexFunc(all.Items, func(it ContextItem) bool { return it.Ring == "d" })
	covered := map[string]bool{all.Items[i].ID: true}
	without, err := TaskContextCut(repo, "T-0002", 0, PackCut{Covered: covered})
	if err != nil {
		t.Fatal(err)
	}
	cut, err := TaskContextCut(repo, "T-0002", 0, PackCut{Covered: covered, SkipTextOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(without.Items) - len(otherRings(without.Items)); n != 4 || cut.TextLeftOut != 4 {
		t.Fatalf("(d) without the cut = %d, counted %d, want 4", n, cut.TextLeftOut)
	}
}

// F-0792 crit. 5, 6: at every budget the other blocks keep at least what the
// package without the cut keeps, the ceiling holds when it held, and once the
// budget cuts a line only its own notice speaks.
func TestContextPackTextBudget(t *testing.T) {
	repo := textRepo(t, 6)
	all, _ := textPacks(t, repo, DefaultContextBudget)
	cuts := 0
	for budget := (len(all.Text()) + 3) / 4; budget > 0; budget -= 3 {
		all, cut := textPacks(t, repo, budget)
		kept := ringIDs(cut.Items)
		for _, r := range ringIDs(otherRings(all.Items)) {
			if !slices.Contains(kept, r) {
				t.Fatalf("budget %d lost %v:\n%s", budget, r, cut.Text())
			}
		}
		if len(all.Text()) <= budget*4 && len(cut.Text()) > budget*4 {
			t.Fatalf("budget %d passed:\n%s", budget, cut.Text())
		}
		if cut.Omitted != nil {
			cuts++
			if cut.TextLeftOut != 0 || textField(t, cut) || strings.Contains(cut.Text(), "words with this card") ||
				!strings.Contains(cut.Text(), "the budget of ") || cut.Omitted["d"] != 0 {
				t.Fatalf("budget %d:\n%s", budget, cut.Text())
			}
		}
	}
	if cuts == 0 {
		t.Fatal("no budget cut a line")
	}
}

// F-0792 crit. 5: the budget cutting only the linked block is a cut too.
func TestContextPackTextBudgetOfTheLinkedBlock(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	for _, id := range []string{"N-0001", "N-0002"} {
		saveTextNote(t, repo, store.Note{ID: id, Title: "Máscara do cpf", Gist: "cpf"})
	}
	rebuildText(t, repo)
	wide := linkedPack(t, repo, "F-0002", 0, PackCut{SkipTextOnly: true}, bases)
	if wide.TextLeftOut == 0 || len(wide.Linked) == 0 {
		t.Fatalf("fixture: text %d, linked %d\n%s", wide.TextLeftOut, len(wide.Linked), wide.Text())
	}
	plain, err := TaskContextCut(repo, "F-0002", 0, PackCut{SkipTextOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	p := linkedPack(t, repo, "F-0002", (len(plain.Text())+3)/4, PackCut{SkipTextOnly: true}, bases)
	text := p.Text()
	if p.Omitted["linked"] == 0 || p.TextLeftOut != 0 || strings.Contains(text, "words with this card") || strings.Contains(text, "(empty:") || !strings.Contains(text, " · linked ") {
		t.Fatalf("linked cut: field %d\n%s", p.TextLeftOut, text)
	}
}

// F-0792 crit. 5: a package whose only notes are the counted ones does not say
// that no note matches the card.
func TestContextPackTextOnlyIsNotEmpty(t *testing.T) {
	repo := linkedCardRepo(t)
	for _, id := range []string{"N-0001", "N-0002"} {
		saveTextNote(t, repo, store.Note{ID: id, Title: "Máscara do cpf"})
	}
	rebuildText(t, repo)
	p, err := TaskContextCut(repo, "F-0002", 0, PackCut{SkipTextOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 0 || p.TextLeftOut == 0 || strings.Contains(p.Text(), "(empty:") {
		t.Fatalf("items %v, field %d:\n%s", ringIDs(p.Items), p.TextLeftOut, p.Text())
	}
}

// F-0792 crit. 6, the accepted exception: the line counts in the ceiling, so
// where it is longer than the one short (d) line it replaces, a budget that
// just holds the package without the cut takes lines of the other blocks.
func TestContextPackTextLineLongerThanWhatItReplaces(t *testing.T) {
	repo := textRepo(t, 0)
	wide, _ := textPacks(t, repo, DefaultContextBudget)
	all, cut := textPacks(t, repo, (len(wide.Text())+3)/4)
	if all.Omitted != nil || cut.Omitted == nil || len(cut.Items) >= len(otherRings(all.Items)) {
		t.Fatalf("omitted: without the cut %v, with it %v:\n%s", all.Omitted, cut.Omitted, cut.Text())
	}
}

// F-0792 crit. 5: a document alone past the ceiling cuts no line, so the
// count is still said: raising the budget is not what brings those notes.
func TestContextPackTextUnderADocumentPastTheBudget(t *testing.T) {
	for name, c := range map[string]struct {
		when        []string
		items, want int
	}{"only text notes": {nil, 0, 2}, "with a note of every card": {[]string{domain.TriggerAlways}, 1, 1}} {
		t.Run(name, func(t *testing.T) {
			repo := linkedCardRepo(t)
			linkedOwner{t: t, clone: repo}.write("content/features/F-0002/spec.md",
				"# S\n\n## Problem\n\nO formulário aceita cpf sem máscara.\n\n"+strings.Repeat("Texto longo da spec. ", 2100)+"\n")
			saveTextNote(t, repo, store.Note{ID: "N-0001", Title: "Máscara do cpf", When: c.when})
			saveTextNote(t, repo, store.Note{ID: "N-0002", Title: "Máscara do cpf"})
			rebuildText(t, repo)
			p, err := TaskContextCut(repo, "F-0002", 0, PackCut{SkipTextOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Items) != c.items || p.Omitted == nil || p.TextLeftOut != c.want || !textField(t, p) ||
				!strings.Contains(p.Text(), "with this card, and such notes rarely serve") || strings.Contains(p.Text(), "(empty:") {
				t.Fatalf("items %v, omitted %v, field %d:\n%s", ringIDs(p.Items), p.Omitted, p.TextLeftOut, p.Text()[len(p.Text())-900:])
			}
		})
	}
}
