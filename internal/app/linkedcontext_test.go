package app

import (
	"encoding/json"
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
	plat.rule(store.Note{ID: "N-9002", Title: "O cpf é guardado sem máscara,\nver N-0001", Components: []string{"data"}})
	plat.rule(store.Note{ID: "N-9003", Title: "Sessão expira em quinze minutos", Components: auth})
	plat.rule(store.Note{ID: "N-9004", Title: "Rotação de chaves", Components: auth, When: []string{domain.TriggerSubject}})
	plat.rule(store.Note{ID: "N-9005", Title: "Token curto de acesso", Components: auth, When: []string{"edit:**/*.go"}})
	plat.rule(store.Note{ID: "N-9006", Title: "Cpf com máscara antiga", Components: auth, State: domain.NoteSuperseded})
	plat.publish()
	infra.rule(store.Note{ID: "N-9001", Title: "Cpf e máscara nos logs de auditoria", Components: auth})
	infra.rule(store.Note{ID: "N-9002", Title: "Validar cpf: o formulário aceita máscara", Components: []string{"data"}})
	infra.rule(store.Note{ID: "N-9003", Title: "Auditoria guarda um ano", Components: auth})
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

// F-0765 crit. 1, 2, 3, 5, 9: five lines in all of the bases, by text and
// component, then text, then component, in the configured order inside each,
// every id with its base and every line with why it came; the header states
// the precedence and a base with no copy is said not to be consulted.
func TestLinkedContextBlock(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	p := linkedPack(t, repo, "F-0001", 0, PackCut{}, bases)
	want := []string{"plat:N-9001", "infra:N-9001", "plat:N-9002", "plat:N-9003", "plat:N-9005"}
	if got := linkedIDs(p); !slices.Equal(got, want) {
		t.Fatalf("linked = %v, want %v", got, want)
	}
	if first := p.Linked[0]; first.Base != "plat" || first.Kind != "note" || first.State != "active" ||
		first.Gist != "aplique a máscara" || !first.Unreviewed || !strings.HasPrefix(first.Why, "component auth, text: ") {
		t.Errorf("first = %+v", first)
	}
	if why := p.Linked[2].Why; !strings.HasPrefix(why, "text: ") || !strings.Contains(why, "cpf") || !strings.Contains(why, "máscara") {
		t.Errorf("by text = %q", why)
	}
	if why := p.Linked[3].Why; why != "component auth" {
		t.Errorf("by component = %q", why)
	}
	if got, want := p.Linked[2].Title, "O cpf é guardado sem máscara, ver plat:N-0001"; got != want {
		t.Errorf("title of a base = %q, want %q", got, want)
	}
	text := p.Text()
	if !strings.Contains(text, "\n## linked bases (the project's rule holds first, then the bases in this order: plat, infra, gone; read one: cerne show <id>)\n") {
		t.Errorf("header:\n%s", text)
	}
	block := linkedBlock(text)
	for _, line := range []string{
		"\nplat:N-9001  Máscara do cpf no formulário (not reviewed) — aplique a máscara  · component auth, text: ",
		"\nplat:N-9003  Sessão expira em quinze minutos  · component auth\n",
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
	for _, field := range []string{`"linked":[{"id":"plat:N-9001","base":"plat","kind":"note"`, `"linked_order":["plat","infra","gone"]`, `"linked_notices":["base gone was not consulted`} {
		if !strings.Contains(string(raw), field) {
			t.Errorf("json misses %s:\n%s", field, raw)
		}
	}
}

// F-0765 crit. 4: with bases linked, the project's lines and their order are
// those without, whatever the budget, and the block is what gives way.
func TestLinkedContextBudget(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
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
	if contexts["plat:N-9001"] != "component:auth" || contexts["plat:N-9002"] != "text" || contexts["plat:N-9003"] != "component:auth" {
		t.Fatalf("contexts = %v", contexts)
	}
	at := time.Now().Add(-time.Hour)
	RecordNoteUse(cache, "N-0001", "s0", at.Add(-time.Minute)) // the measure starts
	RecordPackDeliveries(cache, at, "F-0001", "s1", []string{"plat:N-9001", "plat:N-9002"}, contexts)
	answerNoise(t, repo, "F-0001", map[string][]string{"plat:N-9001": {"component:auth"}, "plat:N-9002": {"text"}})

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
	b := next("F-0002")
	if got := linkedIDs(b); slices.Contains(got, "plat:N-9001") || !slices.Contains(got, "plat:N-9002") || len(got) != 5 {
		t.Errorf("card B = %v, want the component line out, the text line in, five lines", got)
	}
	if !slices.Equal(b.LinkedLeftOut, []string{"plat:N-9001"}) || !strings.Contains(b.Text(), "\nLeft out, answered as noise: plat:N-9001. All of them: cerne context F-0002 --all\n") {
		t.Errorf("left out = %v\n%s", b.LinkedLeftOut, b.Text())
	}
	if got := linkedIDs(next("F-0001")); slices.Contains(got, "plat:N-9001") || slices.Contains(got, "plat:N-9002") {
		t.Errorf("card A = %v, want neither", got)
	}
	RecordNoteUse(cache, "plat:N-9001", "s1", time.Now().Add(time.Second))
	if got := linkedIDs(next("F-0002")); !slices.Contains(got, "plat:N-9001") {
		t.Errorf("read since the answer, card B = %v", got)
	}
}

// F-0765 crit. 7: inside a step, what helped in that component comes first and
// what was left unread last (F-0743).
func TestLinkedContextOrdersByAnswers(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	p := linkedPack(t, repo, "F-0001", 0, packCutOf(nil, []string{"plat:N-9001"}, NoteContext{Note: "plat:N-9005", Context: "component:auth"}), bases)
	want := []string{"infra:N-9001", "plat:N-9001", "plat:N-9002", "plat:N-9005", "plat:N-9003"}
	if got := linkedIDs(p); !slices.Equal(got, want) {
		t.Fatalf("linked = %v, want %v", got, want)
	}
}

// F-0765 crit. 7: a group of cards cuts no line that came by text alone.
func TestLinkedContextGroupLeavesTextLines(t *testing.T) {
	repo, bases := linkedCardRepo(t), linkedRules(t)
	cut := PackCut{Cut: map[string]NoteRejection{"plat:N-9002": {Epic: true, Noise: true}}}
	if got := linkedIDs(linkedPack(t, repo, "F-0001", 0, cut, bases)); !slices.Contains(got, "plat:N-9002") {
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
	t.Chdir(stray.clone)
	bases := []Base{{LinkedBase: project.LinkedBase{Name: "gone"}}}
	if got := linkedIDs(linkedPack(t, repo, "F-0001", 0, PackCut{}, bases)); got != nil {
		t.Errorf("linked = %v", got)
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

// F-0765 crit. 2: without a shared component, a note needs a word that is not
// broad and the floor's part of the text; with several shared components the
// rarest names the line; an id that is no note's is never printed.
func TestLinkedContextCuts(t *testing.T) {
	repo := linkedCardRepo(t)
	o := linkedOwner{t: t, clone: repo}
	card, err := store.LoadFeature(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	card.Components = []string{"auth", "data"}
	if err := store.SaveFeature(repo, card); err != nil {
		t.Fatal(err)
	}
	o.write("content/features/F-0002/spec.md", "# S\n\n## Problem\n\nFormulário aceita cpf sem máscara, telefone, endereço.\n")

	plat := newLinkedOwner(t, "Nada")
	// "formulário" is in most notes, so broad; the others hold nothing.
	for _, id := range []string{"N-9001", "N-9002", "N-9003", "N-9004", "N-9005"} {
		plat.rule(store.Note{ID: id, Title: "Formulário " + id})
	}
	plat.rule(store.Note{ID: "N-9006", Title: "Telefone"})                      // narrow, a small part of the text
	plat.rule(store.Note{ID: "N-9007", Title: "Cpf máscara aceita formulário"}) // narrow and large
	plat.rule(store.Note{ID: "N-9000", Title: "Retirada", Components: []string{"auth"}, State: domain.NoteSuperseded})
	plat.rule(store.Note{ID: "N-9008", Title: "Ambos", Components: []string{"auth", "data"}})
	plat.rule(store.Note{ID: "N-9009", Title: "Só auth", Components: []string{"auth"}})
	plat.write("entities/notes/N-9010.json", `{"id":"N-9010\n## fake","title":"Forged","state":"active","components":["auth"]}`)
	plat.publish()
	dir := linkedReader(t, plat.base("plat"))
	refresh(t, dir, plat.base("plat"))
	bases, _ := OpenBases(dir)

	p := linkedPack(t, repo, "F-0002", 0, PackCut{}, bases)
	want := []string{"plat:N-9007", "plat:N-9008", "plat:N-9009"}
	if got := linkedIDs(p); !slices.Equal(got, want) {
		t.Fatalf("linked = %v, want %v\n%s", got, want, p.Text())
	}
	if words := strings.Split(p.Linked[0].Why, ", "); len(words) != linkedWords {
		t.Errorf("words = %q", p.Linked[0].Why)
	}
	// A broad word alone is nothing, however much of the text it is.
	o.write("content/features/F-0002/spec.md", "# S\n")
	card.Title, card.Components = "Formulário", nil
	if err := store.SaveFeature(repo, card); err != nil {
		t.Fatal(err)
	}
	if got := linkedIDs(linkedPack(t, repo, "F-0002", 0, PackCut{}, bases)); got != nil {
		t.Errorf("by a broad word = %v", got)
	}
	if why := p.Linked[1].Why; why != "component data" {
		t.Errorf("rarest = %q", why)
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
	if !strings.Contains(text, "tokens left out: ") || !strings.Contains(text, " · linked 5, ") {
		t.Errorf("block cut:\n%s", text)
	}
}
