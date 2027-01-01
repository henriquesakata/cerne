package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// rule writes a note of the owner with its tags; publish sends them all.
func (o linkedOwner) rule(n store.Note) {
	o.t.Helper()
	if n.State == "" {
		n.State = domain.NoteActive
	}
	if err := store.SaveNote(o.clone, n); err != nil {
		o.t.Fatal(err)
	}
	o.write("content/notes/"+n.ID+".md", "# "+n.Title+"\n")
}

// linkedCardRepo is this project's clone and index, in the cache layout: the
// cards F-0001 (implemented) and F-0002 about the same text and component, and
// two notes of its own.
func linkedCardRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	o := linkedOwner{t: t, clone: repo}
	if err := store.InitLayout(repo, store.Project{Name: "Reader"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for id, st := range map[string]domain.FeatureState{"F-0001": domain.StateImplemented, "F-0002": domain.StateApproved} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: "Validar cpf", State: st, Components: []string{"auth"}, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		o.write("content/features/"+id+"/spec.md", "# S\n\n## Problem\n\nO formulário aceita cpf sem máscara.\n")
	}
	o.rule(store.Note{ID: "N-0001", Title: "Project rule of auth", Components: []string{"auth"}})
	o.rule(store.Note{ID: "N-0002", Title: "Project rule about cpf"})
	if err := index.Rebuild(repo, filepath.Join(filepath.Dir(repo), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repo
}

// linkedRules opens three bases: plat, infra (only its notes of auth) and
// gone, of which this machine has no copy.
func linkedRules(t *testing.T) []Base {
	t.Helper()
	plat, infra := newLinkedOwner(t, "Deploy pela fila"), newLinkedOwner(t, "Nada do assunto, só cpf e máscara")
	auth := []string{"auth"}
	plat.rule(store.Note{ID: "N-9001", Title: "Máscara do cpf no formulário", Gist: "aplique a máscara", Components: auth, ByAgent: true})
	plat.rule(store.Note{ID: "N-9002", Title: "O formulário guarda cpf sem máscara,\nver N-0001", Components: []string{"data"}})
	plat.rule(store.Note{ID: "N-9003", Title: "O formulário mostra o cpf com máscara", Components: auth})
	plat.rule(store.Note{ID: "N-9004", Title: "Rotação de chaves", Components: auth, When: []string{domain.TriggerSubject}})
	plat.rule(store.Note{ID: "N-9005", Title: "Token curto de acesso", Components: auth, When: []string{"edit:**/*.go"}})
	plat.rule(store.Note{ID: "N-9006", Title: "Cpf com máscara antiga", Components: auth, State: domain.NoteSuperseded})
	plat.publish()
	infra.rule(store.Note{ID: "N-9001", Title: "Cpf e máscara nos logs de auditoria", Components: auth})
	infra.rule(store.Note{ID: "N-9002", Title: "Validar cpf: o formulário aceita máscara", Components: []string{"data"}})
	infra.rule(store.Note{ID: "N-9003", Title: "Máscara de cpf na auditoria", Components: auth})
	infra.publish()

	dir := linkedReader(t)
	cernerc := "project_id = \"reader\"\nbackend = \"/srv/reader.git\"\n[knowledge]\nbases = [" +
		"{name = \"plat\", backend = \"" + plat.origin + "\"}, " +
		"{name = \"infra\", backend = \"" + infra.origin + "\", components = \"auth\"}, " +
		"{name = \"gone\", backend = \"" + plat.origin + ".nothing\"}]\n"
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	refresh(t, dir, plat.base("plat"))
	refresh(t, dir, infra.base("infra"))
	bases, _ := OpenBases(dir)
	return bases
}

// linkedPack is the package of id with the bases' block, under cut's answers.
func linkedPack(t *testing.T, repo, id string, budget int, cut PackCut, bases []Base) TaskPack {
	t.Helper()
	var notices []string
	for _, b := range bases {
		if b.Notice != "" {
			notices = append(notices, b.Notice)
		}
	}
	r := RankLinkedNotes(repo, id, bases, notices)
	cut.Linked = &r
	p, err := TaskContextCut(repo, id, budget, cut)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func linkedIDs(p TaskPack) []string {
	var out []string
	for _, it := range p.Linked {
		out = append(out, it.ID)
	}
	return out
}

func linkedBlock(text string) string {
	_, block, _ := strings.Cut(text, "\n## linked bases")
	block, _, _ = strings.Cut(block, "\n\n## ")
	return block
}

// F-0765 crit. 1, 2, 3, 5, 9: one line of each base in the configured order,
// every id with its base and every line with why it came; the header states the
// precedence and a base with no copy is said not to be consulted.
func TestLinkedContextBlock(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	p := linkedPack(t, repo, "F-0001", 0, PackCut{}, bases)
	if got := linkedIDs(p); len(got) != 2 || got[0] != "plat:N-9001" || !strings.HasPrefix(got[1], "infra:") {
		t.Fatalf("linked = %v, want the best of plat, then of infra", got)
	}
	if it := p.Linked[0]; it.Base != "plat" || it.Kind != "note" || it.State != "active" ||
		it.Gist != "aplique a máscara" || !it.Unreviewed || !strings.HasPrefix(it.Why, "component auth, text: ") {
		t.Errorf("by component and text = %+v", it)
	}
	text := p.Text()
	if !strings.Contains(text, "\n## linked bases (the project's rule holds first, then the bases in this order: plat, infra, gone; read one: cerne show <id>)\n") {
		t.Errorf("header:\n%s", text)
	}
	block := linkedBlock(text)
	for _, line := range []string{
		"\nplat:N-9001  Máscara do cpf no formulário (not reviewed) — aplique a máscara  · component auth, text: ",
		"\nbase gone was not consulted: ",
	} {
		if !strings.Contains(block, line) {
			t.Errorf("block misses %q:\n%s", line, block)
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	// F-0765 crit. 10: the same items in --json, with the base named.
	for _, field := range []string{`"linked":[{"id":"plat:N-`, `"linked_order":["plat","infra","gone"]`, `"linked_notices":["base gone was not consulted`} {
		if !strings.Contains(string(raw), field) {
			t.Errorf("json misses %s:\n%s", field, raw)
		}
	}
}

// ownBases are n bases, a, b, c..., each with one note on the card.
func ownBases(t *testing.T, n int) []Base {
	t.Helper()
	var bases []Base
	for i := range n {
		name := string(rune('a' + i))
		bases = append(bases, choiceBase(t, name, "", store.Note{ID: "N-9001", Title: "Máscara do cpf no formulário"}))
	}
	return bases
}

// F-0765 crit. 4: with bases linked, the project's lines and their order are
// those without, whatever the budget, and the block is what gives way.
func TestLinkedContextBudget(t *testing.T) {
	repo, bases := linkedCardRepo(t), append(ownBases(t, 5), linkedRules(t)[2])
	// A long last line: what the budget cuts of the project leaves room, which
	// the block still does not take.
	if err := store.SaveNote(repo, store.Note{ID: "N-0002", Title: "Project rule about cpf " + strings.Repeat("e mais ", 90), State: domain.NoteActive}); err != nil {
		t.Fatal(err)
	}
	without := func(budget int) TaskPack {
		t.Helper()
		p, err := TaskContext(repo, "F-0002", budget)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	own := (len(without(0).Text()) + 3) / 4
	for name, c := range map[string]struct{ budget, kept int }{
		"wide": {0, 5}, "room for some": {own + 130, -1}, "only the project": {own, 0}, "tight": {own - 20, 0},
	} {
		t.Run(name, func(t *testing.T) {
			plain, p := without(c.budget), linkedPack(t, repo, "F-0002", c.budget, PackCut{}, bases)
			if !slices.EqualFunc(p.Items, plain.Items, func(a, b ContextItem) bool { return a.ID == b.ID && a.Body == b.Body }) || p.Compact != plain.Compact {
				t.Fatalf("project items %v, without bases %v", ringIDs(p.Items), ringIDs(plain.Items))
			}
			// The package without the block and the count of the cut is the
			// package of a project with no base.
			own := func(text string) string {
				text, _, _ = strings.Cut(text, "the budget of ")
				if head, block, ok := strings.Cut(text, "\n## linked bases"); ok {
					_, rest, _ := strings.Cut(block, "\n\n## ")
					return head + "\n## " + rest
				}
				return text
			}
			if own(p.Text()) != own(plain.Text()) {
				t.Errorf("the project's lines changed:\n%s\n--- want\n%s", p.Text(), plain.Text())
			}
			switch n := len(p.Linked); {
			case c.kept < 0 && (n == 0 || n == 5):
				t.Errorf("kept %d lines, want some", n)
			case c.kept >= 0 && n != c.kept:
				t.Errorf("kept %d lines, want %d", n, c.kept)
			}
			cut := 5 - len(p.Linked)
			if p.Omitted["linked"] != cut {
				t.Errorf("omitted = %v, want linked %d", p.Omitted, cut)
			}
			text := p.Text()
			if cut > 0 && !strings.Contains(text, " · linked "+string(rune('0'+cut))) {
				t.Errorf("the count is not shown:\n%s", text)
			}
			if !strings.Contains(text, "base gone was not consulted") {
				t.Errorf("the base not consulted was cut:\n%s", text)
			}
			if c.kept == 0 && c.budget > 0 && name == "only the project" && strings.Contains(text, "left out every neighbourhood item") {
				t.Errorf("nothing of the project was cut:\n%s", text)
			}
		})
	}
}

// answerNoise is card's standing answer: the notes, each in one context.
func answerNoise(t *testing.T, repo, card string, contexts map[string][]string) {
	t.Helper()
	var ids []string
	for id := range contexts {
		ids = append(ids, id)
	}
	raw, err := json.Marshal(contexts)
	if err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"noise": strings.Join(ids, ","), "contexts": string(raw)}, "agent")
	if err := store.AppendEvent(repo, ev); err != nil {
		t.Fatal(err)
	}
}

// F-0765 crit. 6, 7: a line that came by component, answered as noise, leaves
// the next packages of that component; one that came only by text leaves only
// the card's; a read after the answer brings the first one back.
func TestLinkedContextNoise(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	cache := filepath.Dir(repo)
	first := RankLinkedNotes(repo, "F-0001", bases, nil)
	contexts := first.Contexts()
	if contexts["plat:N-9001"] != "component:auth" || contexts["plat:N-9002"] != "text" || contexts["plat:N-9003"] != "component:auth" || contexts["plat:N-9004"] != "" {
		t.Fatalf("contexts = %v", contexts)
	}
	all := []string{"plat:N-9001", "plat:N-9002", "plat:N-9003"}
	at := time.Now().Add(-time.Hour)
	RecordNoteUse(cache, "N-0001", "s0", at.Add(-time.Minute)) // the measure starts
	RecordPackDeliveries(cache, at, "F-0001", "s1", all, contexts)
	answerNoise(t, repo, "F-0001", map[string][]string{all[0]: {"component:auth"}, all[1]: {"text"}, all[2]: {"component:auth"}})

	next := func(card string) TaskPack {
		t.Helper()
		r := RankLinkedNotes(repo, card, bases, nil)
		cut := PackNoteCut(cache, repo, card, r.Contexts(), time.Now())
		cut.Linked = &r
		p, err := TaskContextCut(repo, card, 0, cut)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	plat := func(p TaskPack) []string {
		return slices.DeleteFunc(linkedIDs(p), func(id string) bool { return !strings.HasPrefix(id, "plat:") })
	}
	b := next("F-0002")
	if got := plat(b); !slices.Equal(got, []string{"plat:N-9002"}) {
		t.Errorf("card B = %v, want the component lines out and the text line in", got)
	}
	if !slices.Equal(b.LinkedLeftOut, []string{"plat:N-9001"}) || !strings.Contains(b.Text(), "\nLeft out by earlier answers and reads: plat:N-9001. All of them: cerne context F-0002 --all\n") {
		t.Errorf("left out = %v\n%s", b.LinkedLeftOut, b.Text())
	}
	if got := plat(next("F-0001")); len(got) != 0 {
		t.Errorf("card A = %v, want none of the three", got)
	}
	RecordNoteUse(cache, "plat:N-9001", "s1", time.Now().Add(time.Second))
	if got := plat(next("F-0002")); !slices.Equal(got, []string{"plat:N-9001"}) {
		t.Errorf("read since the answer, card B = %v", got)
	}
}

// F-0765 crit. 7: the base's line goes to what helped in that component, over a
// better ranked note, and leaves a note that was left unread; the one passed
// over is said to be left out (F-0743).
func TestLinkedContextOrdersByAnswers(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)[:1]
	for name, c := range map[string]struct {
		cut  PackCut
		want string
	}{
		"helped": {packCutOf(nil, nil, NoteContext{Note: "plat:N-9002", Context: byText}), "plat:N-9002"},
		"unread": {packCutOf(nil, []string{"plat:N-9001"}), "plat:N-9003"},
		"both":   {packCutOf(nil, []string{"plat:N-9001"}, NoteContext{Note: "plat:N-9002", Context: byText}), "plat:N-9002"},
	} {
		p := linkedPack(t, repo, "F-0001", 0, c.cut, bases)
		if got := linkedIDs(p); !slices.Equal(got, []string{c.want}) || !slices.Equal(p.LinkedLeftOut, []string{"plat:N-9001"}) {
			t.Errorf("%s: linked = %v left out = %v, want %s and plat:N-9001", name, got, p.LinkedLeftOut, c.want)
		}
	}
}

// F-0765 crit. 7: a group of cards cuts no line that came by text alone.
func TestLinkedContextGroupLeavesTextLines(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)[:1]
	cut := PackCut{Cut: map[string]NoteRejection{"plat:N-9002": {Epic: true, Noise: true}}, OwnNoise: map[string]bool{"plat:N-9001": true, "plat:N-9003": true}}
	if got := linkedIDs(linkedPack(t, repo, "F-0001", 0, cut, bases)); !slices.Equal(got, []string{"plat:N-9002"}) {
		t.Errorf("linked = %v", got)
	}
}

// F-0765 crit. 5: a base with no copy is not read at all, from the working
// directory either.
func TestLinkedContextNoCopyIsNotRead(t *testing.T) {
	repo := linkedCardRepo(t)
	stray := linkedOwner{t: t, clone: t.TempDir()}
	if err := store.InitLayout(stray.clone, store.Project{Name: "Stray"}); err != nil {
		t.Fatal(err)
	}
	stray.rule(store.Note{ID: "N-9001", Title: "Stray", Components: []string{"auth"}})
	stray.write("entities/notes/N-9002.json", "not json") // a read would fail on it
	t.Chdir(stray.clone)
	bases := []Base{{LinkedBase: project.LinkedBase{Name: "gone"}}}
	p := linkedPack(t, repo, "F-0001", 0, PackCut{}, bases)
	if got := linkedIDs(p); got != nil || p.LinkedNotices != nil {
		t.Errorf("linked = %v, notices = %v", got, p.LinkedNotices)
	}
}

// F-0765 crit. 1, 5: a base whose index does not answer is not consulted and
// says so, for the caller to have it rebuilt; a project with no base ranks
// nothing and prints no block.
func TestLinkedContextBrokenIndexAndNoBase(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	if err := os.WriteFile(bases[0].IndexPath, []byte("not a database, at all, and long enough to be read as one"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := RankLinkedNotes(repo, "F-0001", bases[:1], nil)
	if len(r.Failed) != 1 || !r.Failed[0].IndexFailed || r.Failed[0].Base != "plat" {
		t.Fatalf("failed = %+v", r.Failed)
	}
	MarkFailedIndexes(bases, r.Failed)
	p, err := TaskContextCut(repo, "F-0001", 0, PackCut{Linked: &r})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Linked) != 0 || !strings.Contains(p.Text(), "base plat was not consulted: its copy could not be searched: ") || !strings.Contains(p.Text(), "; 'cerne pull' rebuilds it\n") {
		t.Errorf("block:\n%s", p.Text())
	}
	none := RankLinkedNotes(repo, "F-0001", nil, nil)
	p, err = TaskContextCut(repo, "F-0001", 0, PackCut{Linked: &none})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.Text(), "linked bases") || p.LinkedOrder != nil {
		t.Errorf("no base, yet:\n%s", p.Text())
	}
}

// choiceBase links one base holding the notes given, plus notes on nothing so
// the words of the card are rare in it, and returns it open.
func choiceBase(t *testing.T, name, components string, notes ...store.Note) Base {
	t.Helper()
	o := newLinkedOwner(t, "Nada")
	for i := range 20 {
		o.rule(store.Note{ID: fmt.Sprintf("N-80%02d", i), Title: "Assunto sem relação"})
	}
	for _, n := range notes {
		o.rule(n)
		if body := noteBodies[n.Title]; body != "" {
			o.write("content/notes/"+n.ID+".md", "# "+n.Title+"\n\n"+body+"\n")
		}
	}
	o.publish()
	dir := linkedReader(t)
	cernerc := "project_id = \"reader\"\nbackend = \"/srv/reader.git\"\n[knowledge]\nbases = [{name = \"" + name +
		"\", backend = \"" + o.origin + "\", components = \"" + components + "\"}]\n"
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	refresh(t, dir, o.base(name))
	bases, _ := OpenBases(dir)
	return bases[0]
}

// noteBodies are the bodies of choiceBase's notes that have one, by title.
var noteBodies = map[string]string{
	"Painel": "Cpf, máscara, formulário e validar. " + strings.Repeat("lorem ipsum dolor sit amet ", 400),
	"Outro":  "estorno " + strings.Repeat("lorem ipsum ", 50),
}

// card rewrites card F-0002 and returns the lines it gets from bases.
func card(t *testing.T, repo, title, spec string, bases ...Base) []string {
	t.Helper()
	f, err := store.LoadFeature(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	f.Title = title
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	linkedOwner{t: t, clone: repo}.write("content/features/F-0002/spec.md", spec)
	return linkedIDs(linkedPack(t, repo, "F-0002", 0, PackCut{}, bases))
}

// F-0765 crit. 2: the whole spec is the question, not its first words; a long
// note does not beat a short one on the subject; a line far below the best of
// its base leaves.
func TestLinkedContextChoice(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "",
		store.Note{ID: "N-9001", Title: "Painel"},
		store.Note{ID: "N-9002", Title: "Estorno de cobrança"},
		store.Note{ID: "N-9003", Title: "Outro"},
		store.Note{ID: "N-9004", Title: "Máscara do cpf no formulário"})
	const spec = "---\ncerne_id: F-0002\n---\n\n# S\n\n## Problem\n\nO formulário aceita cpf sem máscara, telefone, endereço, bairro, cidade, estado, país.\n\n## Criteria\n\nO estorno de uma cobrança volta.\n"
	got := card(t, repo, "Validar cpf", spec, b)
	within := RankLinkedNotes(repo, "F-0002", []Base{b}, nil).Contexts()
	if within["plat:N-9002"] == "" || within["plat:N-9004"] == "" {
		t.Fatalf("within the cut = %v, want the note of a word only the criteria hold", within)
	}
	if within["plat:N-9001"] != "" || within["plat:N-9003"] != "" {
		t.Errorf("within the cut = %v: a long note on nothing in particular is below it", within)
	}
	if len(got) != 1 || within[got[0]] == "" {
		t.Errorf("linked = %v, want one of them", got)
	}
	// The frontmatter is not the card's text.
	if got := card(t, repo, "Zzz", "---\ncerne_id: estorno\n---\n\n# S\n\nqwerty\n", b); got != nil {
		t.Errorf("by the frontmatter = %v", got)
	}
}

// F-0765 crit. 1: one line of a base, whatever it has to give, and five in all,
// the bases in the configured order.
func TestLinkedContextCaps(t *testing.T) {
	repo := linkedCardRepo(t)
	var notes []store.Note
	for _, id := range []string{"N-9001", "N-9002", "N-9003"} {
		notes = append(notes, store.Note{ID: id, Title: "Máscara do cpf no formulário"})
	}
	const spec = "# S\n\n## Problem\n\nCpf sem máscara.\n"
	if got := card(t, repo, "Validar cpf", spec, choiceBase(t, "plat", "", notes...)); !slices.Equal(got, []string{"plat:N-9001"}) {
		t.Errorf("one base = %v", got)
	}
	want := []string{"a:N-9001", "b:N-9001", "c:N-9001", "d:N-9001", "e:N-9001"}
	if got := card(t, repo, "Validar cpf", spec, ownBases(t, 6)...); !slices.Equal(got, want) {
		t.Errorf("six bases = %v, want %v", got, want)
	}
}

// F-0765 crit. 2, 7: the best note out as noise gives the line to the next
// within the cut, and to none when no other is within it.
func TestLinkedContextNextWithinTheCut(t *testing.T) {
	repo := linkedCardRepo(t)
	near := choiceBase(t, "near", "", store.Note{ID: "N-9001", Title: "Estorno de cobrança"}, store.Note{ID: "N-9002", Title: "Estorno de cobrança"})
	far := choiceBase(t, "far", "", store.Note{ID: "N-9001", Title: "Estorno de cobrança"}, store.Note{ID: "N-9002", Title: "Outro"})
	card(t, repo, "Estorno de cobrança", "# S\n\nestorno de cobrança\n")
	cut := PackCut{OwnNoise: map[string]bool{"near:N-9001": true, "far:N-9001": true}}
	p := linkedPack(t, repo, "F-0002", 0, cut, []Base{near, far})
	if got := linkedIDs(p); !slices.Equal(got, []string{"near:N-9002"}) {
		t.Errorf("linked = %v", got)
	}
	if want := []string{"near:N-9001", "far:N-9001"}; !slices.Equal(p.LinkedLeftOut, want) {
		t.Errorf("left out = %v, want %v", p.LinkedLeftOut, want)
	}
}

// F-0765 crit. 9: the list's filter is applied before the cuts, so a note
// outside it does not set the score the others are cut by.
func TestLinkedContextFilterBeforeCut(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "auth",
		store.Note{ID: "N-9001", Title: "Estorno de cobrança com máscara do cpf no formulário", Components: []string{"data"}},
		store.Note{ID: "N-9002", Title: "Outro", Components: []string{"auth"}})
	got := card(t, repo, "Validar cpf", "# S\n\nEstorno de cobrança com máscara no formulário.\n", b)
	if !slices.Equal(got, []string{"plat:N-9002"}) {
		t.Errorf("linked = %v", got)
	}
}

// F-0765 crit. 2: the words of a line are at most three, those in its title or
// gist first; with several shared components the rarest names it, and a shared
// component alone brings nothing. An id that is no note's is never printed.
func TestLinkedContextReason(t *testing.T) {
	repo := linkedCardRepo(t)
	f, err := store.LoadFeature(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"auth", "data"}
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	o := newLinkedOwner(t, "Nada")
	for i := range 20 {
		o.rule(store.Note{ID: fmt.Sprintf("N-80%02d", i), Title: "Assunto sem relação"})
	}
	o.rule(store.Note{ID: "N-9001", Title: "Estorno", Gist: "máscara", Components: []string{"auth", "data"}})
	o.write("content/notes/N-9001.md", "# Estorno\n\ncpf telefone endereço bairro\n")
	// Its gist makes these words common among the titles and gists of the base.
	o.rule(store.Note{ID: "N-9002", Title: "Sessão", Gist: "cpf telefone endereço", Components: []string{"auth"}})
	// Notes no longer in force do not make a component a common one.
	o.rule(store.Note{ID: "N-9000", Title: "Estorno", Components: []string{"data"}, State: domain.NoteSuperseded})
	o.rule(store.Note{ID: "N-8999", Title: "Estorno", Components: []string{"data"}, State: domain.NoteSuperseded})
	o.write("entities/notes/N-9010.json", `{"id":"N-9010\n## fake","title":"Estorno cpf máscara telefone endereço bairro","state":"active"}`)
	o.write("content/notes/N-9010.md", "# Estorno cpf máscara telefone endereço bairro\n")
	o.publish()
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	bases, _ := OpenBases(dir)
	card(t, repo, "Validar cpf", "# S\n\ncpf telefone endereço bairro máscara estorno\n", bases...)
	p := linkedPack(t, repo, "F-0002", 0, PackCut{}, bases)
	if got := linkedIDs(p); !slices.Equal(got, []string{"plat:N-9001"}) {
		t.Fatalf("linked = %v\n%s", got, p.Text())
	}
	why := p.Linked[0].Why
	if !strings.HasPrefix(why, "component data, text: ") || len(strings.Split(why, ", ")) != 1+linkedWords ||
		!strings.Contains(why, "estorno") || !strings.Contains(why, "máscara") || !strings.HasSuffix(why, ", bairro") {
		t.Errorf("why = %q", why)
	}
}

// F-0765 crit. 2, 7: a note only for its subject is not brought under a
// component it shares, so only the card that answers cuts it.
func TestLinkedContextSubjectNoteIsByText(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "", store.Note{ID: "N-9001", Title: "Estorno de cobrança", Components: []string{"auth"}, When: []string{domain.TriggerSubject}})
	card(t, repo, "Estorno", "# S\n\nestorno\n", b)
	r := RankLinkedNotes(repo, "F-0002", []Base{b}, nil)
	if got := r.Contexts()["plat:N-9001"]; got != byText {
		t.Errorf("context = %q", got)
	}
}

// F-0765 crit. 2: a card with no spec asks with the document of its stage.
func TestLinkedContextCardWithNoSpec(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "", store.Note{ID: "N-9001", Title: "Estorno de cobrança"})
	f, err := store.LoadFeature(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	f.State, f.Title = domain.StateInDevelopment, "Zzz"
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, "content", "features", "F-0002", "spec.md")); err != nil {
		t.Fatal(err)
	}
	linkedOwner{t: t, clone: repo}.write("content/features/F-0002/plan.md", "# P\n\nO estorno.\n")
	if got := linkedIDs(linkedPack(t, repo, "F-0002", 0, PackCut{}, []Base{b})); !slices.Equal(got, []string{"plat:N-9001"}) {
		t.Errorf("linked = %v", got)
	}
}

// F-0765 crit. 7: only the lines the block would have held are said to be left
// out, and none when the budget leaves no block.
func TestLinkedContextLeftOutOnlyWhatWouldShow(t *testing.T) {
	repo := linkedCardRepo(t)
	var notes []store.Note
	for _, id := range []string{"N-9001", "N-9002", "N-9003", "N-9004"} {
		notes = append(notes, store.Note{ID: id, Title: "Máscara do cpf " + id})
	}
	b := choiceBase(t, "plat", "", notes...)
	noisy := PackCut{OwnNoise: map[string]bool{"plat:N-9001": true, "plat:N-9002": true}}
	p := linkedPack(t, repo, "F-0002", 0, noisy, []Base{b})
	if got := linkedIDs(p); !slices.Equal(got, []string{"plat:N-9003"}) {
		t.Errorf("linked = %v", got)
	}
	if !slices.Equal(p.LinkedLeftOut, []string{"plat:N-9001"}) {
		t.Errorf("left out = %v, want the one --all would show", p.LinkedLeftOut)
	}
	if cut := linkedPack(t, repo, "F-0002", 1, noisy, []Base{b}); cut.LinkedLeftOut != nil {
		t.Errorf("no block, left out = %v", cut.LinkedLeftOut)
	}
}

// F-0765 crit. 7: at every budget, what is said to be left out is what the same
// command with --all prints.
func TestLinkedContextLeftOutAtEveryBudget(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "",
		store.Note{ID: "N-9001", Title: "Máscara do cpf no formulário", Gist: strings.Repeat("longa ", 45)},
		store.Note{ID: "N-9002", Title: "Máscara do cpf no formulário"},
		store.Note{ID: "N-9003", Title: "Máscara do cpf no formulário"})
	noisy := PackCut{OwnNoise: map[string]bool{"plat:N-9001": true}}
	said := 0
	full := len(linkedPack(t, repo, "F-0002", 0, PackCut{}, []Base{b}).Text()) / 4
	for budget := full - 150; budget <= full+10; budget += 5 {
		p := linkedPack(t, repo, "F-0002", budget, noisy, []Base{b})
		all := linkedIDs(linkedPack(t, repo, "F-0002", budget, PackCut{}, []Base{b}))
		said += len(p.LinkedLeftOut)
		for _, id := range p.LinkedLeftOut {
			if !slices.Contains(all, id) || slices.Contains(linkedIDs(p), id) {
				t.Fatalf("budget %d says %s left out; --all prints %v", budget, id, all)
			}
		}
	}
	if said == 0 {
		t.Fatal("no budget left anything out")
	}
}

// F-0765 crit. 1: text of a base has no control character and no endless line.
func TestLinkedContextTextOfABase(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "", store.Note{ID: "N-9001", Title: "Estorno\x1b[2K\x07 \u202eoculto " + strings.Repeat("x", 400), Gist: strings.Repeat("y", 400)})
	got := card(t, repo, "Estorno", "# S\n\nestorno\n", b)
	if len(got) != 1 {
		t.Fatalf("linked = %v", got)
	}
	p := linkedPack(t, repo, "F-0002", 0, PackCut{}, []Base{b})
	it := p.Linked[0]
	if strings.ContainsAny(it.Title, "\x1b\x07\u202e") || len([]rune(it.Title)) > baseLineMax+1 || !strings.HasSuffix(it.Title, "…") || len([]rune(it.Gist)) > baseLineMax+1 {
		t.Errorf("title = %q gist = %d", it.Title, len(it.Gist))
	}
}

// F-0765 crit. 7: the card's own answer is read even when no group of cards
// could cut anything, as for lines by text alone.
func TestLinkedContextOwnNoiseByTextAlone(t *testing.T) {
	repo := linkedCardRepo(t)
	answerNoise(t, repo, "F-0001", map[string][]string{"plat:N-9002": {"text"}})
	cut := PackNoteCut(filepath.Dir(repo), repo, "F-0001", map[string]string{"plat:N-9002": "text"}, time.Now())
	if !cut.OwnNoise["plat:N-9002"] {
		t.Errorf("cut = %+v", cut)
	}
}

// F-0765 crit. 5: a list the project cannot read is said in the block.
func TestLinkedContextRefusedList(t *testing.T) {
	repo := linkedCardRepo(t)
	p := linkedPack(t, repo, "F-0001", 0, PackCut{}, nil)
	if p.LinkedNotices != nil {
		t.Fatalf("notices = %v", p.LinkedNotices)
	}
	r := RankLinkedNotes(repo, "F-0001", nil, []string{"linked bases not read: bad list"})
	p, err := TaskContextCut(repo, "F-0001", 0, PackCut{Linked: &r})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Text(), "\n## linked bases (the project's rule holds first; read one: cerne show <id>)\nlinked bases not read: bad list\n") {
		t.Errorf("block:\n%s", p.Text())
	}
}

// F-0765 crit. 4: when only the block is cut, the package does not say its own
// items were.
func TestLinkedContextBudgetWithNoProjectItem(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	for _, id := range []string{"N-0001", "N-0002"} {
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Old", State: domain.NoteSuperseded}); err != nil {
			t.Fatal(err)
		}
	}
	plain, err := TaskContext(repo, "F-0002", 0)
	if err != nil {
		t.Fatal(err)
	}
	text := linkedPack(t, repo, "F-0002", (len(plain.Text())+3)/4, PackCut{}, bases).Text()
	if !strings.Contains(text, "tokens left out: ") || !strings.Contains(text, " · linked 2, ") {
		t.Errorf("block cut:\n%s", text)
	}
}

// F-0816 crit. 4, 5: a base's note follows the about: its base recorded, and
// gives its line to the next one; one the card links stays, and so does --all.
func TestLinkedContextNoteOffSubject(t *testing.T) {
	repo := linkedCardRepo(t)
	b := choiceBase(t, "plat", "",
		store.Note{ID: "N-9001", Title: "Estorno de cobrança pelo quadro", When: []string{"about:jira"}},
		store.Note{ID: "N-9002", Title: "Estorno de cobrança pelo caixa"})
	pack := func(spec string, all bool) TaskPack {
		card(t, repo, "Estorno de cobrança pelo quadro", spec, b)
		return linkedPack(t, repo, "F-0002", 0, PackCut{All: all}, []Base{b})
	}
	p := pack("# S\n\nestorno\n", false)
	if got := linkedIDs(p); !slices.Equal(got, []string{"plat:N-9002"}) || len(p.LinkedLeftOut) != 0 {
		t.Errorf("off its subject: %v, left out %v", got, p.LinkedLeftOut)
	}
	for name, p := range map[string]TaskPack{
		"about jira": pack("# S\n\nestorno no Jira\n", false),
		"linked":     pack("# S\n\nestorno, ver [[plat:N-9001]]\n", false),
		"--all":      pack("# S\n\nestorno\n", true),
	} {
		if got := linkedIDs(p); !slices.Equal(got, []string{"plat:N-9001"}) {
			t.Errorf("%s: %v", name, got)
		}
	}
	// Linked by the epic alone.
	pack("# S\n\nestorno\n", false)
	f, err := store.LoadFeature(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	f.Parent = "F-0001"
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	linkedOwner{t: t, clone: repo}.write("content/features/F-0001/spec.md", "# S\n\nver [[plat:N-9001]]\n")
	if got := linkedIDs(linkedPack(t, repo, "F-0002", 0, PackCut{}, []Base{b})); !slices.Equal(got, []string{"plat:N-9001"}) {
		t.Errorf("linked by the epic: %v", got)
	}
}

// packCutOf rejects noise by a `noise` answer and unread by unread deliveries,
// and says helped helped in their component.
func packCutOf(noise, unread []string, helped ...NoteContext) PackCut {
	p := PackCut{Cut: map[string]NoteRejection{}, Helped: map[NoteContext]bool{}}
	for _, id := range noise {
		p.Cut[id] = NoteRejection{Context: true, Noise: true}
	}
	for _, id := range unread {
		p.Cut[id] = NoteRejection{Context: true}
	}
	for _, h := range helped {
		p.Helped[h] = true
	}
	return p
}
