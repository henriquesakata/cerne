package app

import (
	"fmt"
	"maps"
	"math"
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

// aboutRepo is an indexed backend about an invented bakery: a note, a
// decision, a runbook, a reference and cards of every state the package tells
// apart. extra runs before the index is built.
func aboutRepo(t *testing.T, extra ...func(o linkedOwner)) AboutRequest {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	o := linkedOwner{t: t, clone: repo}
	now := time.Now().UTC()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(store.InitLayout(repo, store.Project{Name: "Bakery"}))
	o.rule(store.Note{ID: "N-0001", Title: "Sourdough proofing needs a cold oven", Gist: "proof overnight in the fridge"})
	o.rule(store.Note{ID: "N-0002", Title: "Invoice rounding happens once", Gist: "round at the total"})
	for i, title := range []string{"Flour supplier contract", "Delivery van schedule", "Till closing checklist", "Allergen labels per loaf", "Weekend staffing", "Mixer maintenance vendor"} {
		o.rule(store.Note{ID: fmt.Sprintf("N-%04d", 101+i), Title: title})
	}
	must(store.SaveDecision(repo, store.Decision{ID: "D-0001", Title: "Sourdough proofing is scheduled at night", State: domain.DecisionActive, CreatedAt: now}))
	o.write("content/decisions/D-0001.md", "# Sourdough proofing is scheduled at night\n\nThe night shift owns the dough.\n")
	must(store.SaveRunbook(repo, store.Runbook{ID: "RB-0001", Title: "Restart the sourdough proofing chamber", State: domain.RunbookActive, CreatedAt: now}))
	o.write("content/runbooks/RB-0001.md", "# Restart the sourdough proofing chamber\n\nUnplug it.\n")
	must(store.SaveReference(repo, store.Reference{ID: "R-0001", Title: "Sourdough proofing handbook", State: domain.ReferenceCurrent, CreatedAt: now}))
	o.write("content/references/R-0001.md", "# Sourdough proofing handbook\n\nA book.\n")
	card := func(id, title, parent string, st domain.FeatureState) {
		must(store.SaveFeature(repo, store.Feature{ID: id, Title: title, State: st, Parent: parent, CreatedAt: now, UpdatedAt: now}))
		o.write("content/features/"+id+"/spec.md", "# "+title+"\n\n## Problem\n\nSourdough proofing drifts.\n")
	}
	card("F-0001", "Sourdough proofing timer", "", domain.StateImplemented)
	card("F-0002", "Sourdough proofing alarm", "", domain.StateDone)
	card("F-0003", "Sourdough proofing dashboard", "", domain.StateInDevelopment)
	card("E-0004", "Sourdough proofing epic", "", domain.StateImplemented)
	card("F-0005", "Sourdough proofing sensor", "E-0004", domain.StateImplemented)
	card("F-0006", "Sourdough proofing report", "", domain.StateImplemented)
	card("E-0007", "Sourdough proofing childless epic", "", domain.StateDone)
	for _, f := range extra {
		f(o)
	}
	db := filepath.Join(filepath.Dir(repo), "index.db")
	must(index.Rebuild(repo, db, time.Time{}))
	return AboutRequest{RepoDir: repo, DBPath: db}
}

func aboutOf(t *testing.T, r AboutRequest, questions ...string) AboutPack {
	t.Helper()
	r.Questions = questions
	p, err := AboutContext(r)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func aboutIDs(items []AboutItem) (ids []string) {
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	return ids
}

// F-0774 crit. 1, 2: one package for several questions, each note, decision or
// runbook in force once, with its summary and the question that brought it.
func TestAboutPackJoinsTheQuestions(t *testing.T) {
	r := aboutRepo(t)
	p := aboutOf(t, r, "sourdough proofing", "cold oven sourdough", "sourdough proofing")
	if len(p.Questions) != 2 {
		t.Fatalf("a repeated question counts once: %+v", p.Questions)
	}
	var all []AboutItem
	for _, q := range p.Questions {
		for _, it := range q.Items {
			if it.Question != q.Question {
				t.Errorf("%s: question %q under %q", it.ID, it.Question, q.Question)
			}
		}
		all = append(all, q.Items...)
	}
	if got := aboutIDs(all); !slices.Equal(got, []string{"D-0001", "N-0001", "RB-0001"}) {
		t.Fatalf("items = %v, want each of the note, decision and runbook once, no reference and no card", got)
	}
	text := p.Text()
	for _, want := range []string{"## sourdough proofing\n", "## cold oven sourdough\n",
		"N-0001  note  Sourdough proofing needs a cold oven — proof overnight in the fridge\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "\nN-0001  ") != 1 || strings.ContainsAny(text, "«»") {
		t.Errorf("one line per document, no search marks:\n%s", text)
	}
}

// F-0774 crit. 1: a question whose answers are all listed elsewhere names them.
func TestAboutPackNamesWhatIsListedElsewhere(t *testing.T) {
	p := aboutOf(t, aboutRepo(t), "invoice rounding", "invoice rounding total")
	q := p.Questions[1]
	if len(q.Items) != 0 || q.Unanswered || !slices.Equal(q.Elsewhere, []string{"N-0002"}) {
		t.Fatalf("second question: %+v", q)
	}
	if !strings.Contains(p.Text(), "Listed under another question: N-0002\n") {
		t.Fatalf("text:\n%s", p.Text())
	}
}

// F-0774 crit. 6: a question nothing in force answers says so, alone or beside
// an answered one, and takes no weak result.
func TestAboutPackSaysWhatNothingAnswers(t *testing.T) {
	r := aboutRepo(t)
	for _, qs := range [][]string{{"kubernetes ingress certificates"}, {"invoice rounding", "kubernetes ingress certificates"}} {
		p := aboutOf(t, r, qs...)
		q := p.Questions[len(qs)-1]
		if !q.Unanswered || len(q.Items) != 0 {
			t.Fatalf("%v: %+v", qs, q)
		}
		if !strings.Contains(p.Text(), "## kubernetes ingress certificates\nNo note, decision or runbook in force answers this question.\n") {
			t.Fatalf("text:\n%s", p.Text())
		}
	}
}

// F-0774 crit. 6: an answer that covers only part of the question is marked,
// and comes after the covered ones.
func TestAboutPackMarksAPartialAnswer(t *testing.T) {
	p := aboutOf(t, aboutRepo(t), "invoice rounding webhook retries", "cold oven sourdough")
	last := p.Questions[1]
	if p.Questions[0].Partial || !last.Partial || last.Question != "invoice rounding webhook retries" {
		t.Fatalf("questions: %+v", p.Questions)
	}
	if !strings.Contains(p.Text(), "## invoice rounding webhook retries  (covered only in part)\n") {
		t.Fatalf("text:\n%s", p.Text())
	}
}

// F-0774 crit. 3: apart, up to three delivered cards per question, no epic,
// none still in development.
func TestAboutPackShowsDeliveredCards(t *testing.T) {
	p := aboutOf(t, aboutRepo(t), "sourdough proofing")
	var ids []string
	for _, c := range p.Cards {
		ids = append(ids, c.ID)
		if !strings.HasPrefix(c.Line, c.ID+" [") {
			t.Errorf("line: %q", c.Line)
		}
	}
	if len(ids) != 3 || slices.Contains(ids, "F-0003") || slices.Contains(ids, "E-0004") || slices.Contains(ids, "E-0007") {
		t.Fatalf("cards = %v", ids)
	}
	if !strings.Contains(p.Text(), "\n## delivered cards like this (read one: cerne show <id>)\n") {
		t.Fatalf("text:\n%s", p.Text())
	}
}

// F-0774 crit. 4: --file adds the notes tied to the path by a trigger or a
// citation, with the reason; one a question listed is not repeated, and a
// covered one is counted.
func TestAboutPackAddsTheNotesOfFiles(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		o.rule(store.Note{ID: "N-0201", Title: "Kneading loop holds the lock", Gist: "release it first", When: []string{"edit:kitchen/**"}})
		o.rule(store.Note{ID: "N-0202", Title: "Ledger writer", Gist: "append only"})
		o.write("content/notes/N-0202.md", "# Ledger writer\n\nSee `kitchen/mixer.go` before a change.\n")
		o.rule(store.Note{ID: "N-0203", Title: "Checked rule", When: []string{"edit:kitchen/mixer.go"}})
		o.rule(store.Note{ID: "N-0204", Title: "Sourdough starter ratio", When: []string{"edit:kitchen/mixer.go"}})
		o.rule(store.Note{ID: "N-0205", Title: "Old mixer rule", When: []string{"edit:kitchen/mixer.go"}, State: domain.NoteSuperseded})
	})
	r.Files, r.Covered = []string{"kitchen/mixer.go"}, map[string]bool{"N-0203": true}
	p := aboutOf(t, r, "sourdough starter ratio")
	why := map[string]string{}
	for _, it := range p.Files {
		why[it.ID] = it.Why
	}
	want := map[string]string{"N-0201": "edit:kitchen/**", "N-0202": "kitchen/mixer.go"}
	if !maps.Equal(why, want) || !slices.Equal(p.Covered, []string{"N-0203"}) {
		t.Fatalf("files = %v covered = %v", why, p.Covered)
	}
	text := p.Text()
	for _, want := range []string{"\n## notes on the files given\n",
		"N-0201  note  Kneading loop holds the lock — release it first  · edit:kitchen/**\n",
		"1 note on these files is covered by a check that fails before the push: --all lists it.\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

// F-0774 crit. 5: past the budget the cards leave first, then the file notes,
// then the answers, those covered in part first; a line says what left and how
// to list it, and no question leaves.
func TestAboutPackKeepsTheBudget(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		o.rule(store.Note{ID: "N-0201", Title: "Kneading loop holds the lock", When: []string{"edit:kitchen/**"}})
	})
	r.Files = []string{"kitchen/mixer.go"}
	whole := aboutOf(t, r, "invoice rounding webhook retries", "sourdough proofing cold")
	bare := whole
	bare.Titles = nil // the titles leave first
	r.Budget = len(bare.Text())/4 + 10
	p := aboutOf(t, r, "invoice rounding webhook retries", "sourdough proofing cold")
	if text := p.Text(); len(text) > r.Budget*4 || len(p.Cards) == len(whole.Cards) || len(p.Files) != 1 ||
		!strings.Contains(text, "\nLeft out by --budget: ") ||
		!strings.Contains(text, `List them: a higher --budget, or cerne search "<question>".`) {
		t.Fatalf("budget %d, %d bytes:\n%s", r.Budget, len(p.Text()), p.Text())
	}
	r.Budget = 1
	p = aboutOf(t, r, "invoice rounding webhook retries", "sourdough proofing cold")
	text := p.Text()
	for _, want := range []string{"## sourdough proofing cold\n", "## invoice rounding webhook retries  (covered only in part)\n",
		"Left out by --budget.\n", "Left out by --budget: 4 answers, 1 note on the files, 3 delivered cards, "} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	r.Budget = len(whole.Text())/4 - 1
	for p = aboutOf(t, r, "invoice rounding webhook retries", "sourdough proofing cold"); len(p.Files) > 0; r.Budget -= 10 {
		p = aboutOf(t, r, "invoice rounding webhook retries", "sourdough proofing cold")
	}
	if len(p.Cards) != 0 || len(p.Questions[0].Items) != 3 {
		t.Fatalf("the file notes leave after the cards and before the answers:\n%s", p.Text())
	}
}

// F-0774 crit. 2, 5: a linked base answers one line, the base's name in the id
// and the question that brought it; an unconsulted base is said.
func TestAboutPackAsksTheLinkedBases(t *testing.T) {
	r := aboutRepo(t)
	r.Bases = linkedRules(t)
	p := aboutOf(t, r, "rotação de chaves", "cpf máscara formulário")
	var ids []string
	for _, it := range p.Linked {
		ids = append(ids, it.Base)
		if !strings.HasPrefix(it.ID, it.Base+":N-") || it.Question == "" {
			t.Errorf("linked line: %+v", it)
		}
	}
	if !slices.Equal(ids, []string{"plat", "infra"}) {
		t.Fatalf("one line a base, in order: %+v", p.Linked)
	}
	text := p.Text()
	for _, want := range []string{"\n## linked bases (the project's rule holds first; read one: cerne show <id>)\n", "plat:N-9004  note  Rotação de chaves", "gone"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

// F-0774 crit. 2: the delivery of the package, with no card, counts for the
// note and cuts no card's package, even beside an unread delivery of a real
// card in the same group.
func TestAboutDeliveryCountsForTheNoteAndNoCard(t *testing.T) {
	cache := t.TempDir()
	now := time.Now()
	group := map[string]string{"plat:N-0001": "path:kitchen/mixer.go"}
	RecordNoteUse(cache, "N-0009", "s0", now.Add(-time.Hour))
	RecordPackDeliveries(cache, now, "", "s1", []string{"N-0001"}, map[string]string{"N-0001": "about"})
	if got := NoteDeliveries(cache)["N-0001"].Count; got != 1 {
		t.Fatalf("count = %d", got)
	}
	// Two cards that left a note unread cut it: one with no card must not be
	// the second of them.
	RecordPackDeliveries(cache, now, "", "s2", []string{"plat:N-0001"}, group)
	RecordPackDeliveries(cache, now, "F-0001", "s3", []string{"plat:N-0001"}, group)
	r := aboutRepo(t)
	if cut := PackNoteCut(cache, r.RepoDir, "F-0003", group, now); len(cut.Cut) != 0 {
		t.Fatalf("cut %v", cut.Cut)
	}
	// The group does cut with a second real card, so the fixture can fail.
	RecordPackDeliveries(cache, now, "F-0002", "s4", []string{"plat:N-0001"}, group)
	if cut := PackNoteCut(cache, r.RepoDir, "F-0003", group, now); len(cut.Cut) != 1 {
		t.Fatalf("control: cut %v", cut.Cut)
	}
}

// F-0774 crit. 2: every id a base's line cites carries the base's name once,
// in the summary of a decision, of a runbook and of a note with or without a
// gist.
func TestAboutPackNamesABasesIDsOnce(t *testing.T) {
	now := time.Now().UTC()
	plat := newLinkedOwner(t, "Unrelated rule")
	plat.rule(store.Note{ID: "N-9101", Title: "Glaze with a gist", Gist: "brush it after N-0100"})
	plat.rule(store.Note{ID: "N-9102", Title: "Crumb without a gist"})
	plat.write("content/notes/N-9102.md", "# Crumb without a gist\n\nThe crumb follows N-0100 closely.\n")
	if err := store.SaveDecision(plat.clone, store.Decision{ID: "D-9101", Title: "Lamination owner", State: domain.DecisionActive, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	plat.write("content/decisions/D-9101.md", "# Lamination owner\n\nLamination follows N-0100 closely.\n")
	if err := store.SaveRunbook(plat.clone, store.Runbook{ID: "RB-9101", Title: "Proofer restart", State: domain.RunbookActive, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	plat.write("content/runbooks/RB-9101.md", "# Proofer restart\n\nProofer restart follows N-0100 closely.\n")
	plat.publish()
	dir := linkedReader(t)
	cernerc := "project_id = \"reader\"\nbackend = \"/srv/reader.git\"\n[knowledge]\nbases = [{name = \"plat\", backend = \"" + plat.origin + "\"}]\n"
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	refresh(t, dir, plat.base("plat"))
	bases, _ := OpenBases(dir)
	for question, id := range map[string]string{"glaze gist": "plat:N-9101", "crumb closely": "plat:N-9102",
		"lamination closely": "plat:D-9101", "proofer restart closely": "plat:RB-9101"} {
		var p AboutPack
		p.addLinked(bases, nil, []string{question})
		if len(p.Linked) != 1 || p.Linked[0].ID != id {
			t.Fatalf("%q: %+v", question, p.Linked)
		}
		if s := p.Linked[0].Summary; !strings.Contains(s, "plat:N-0100") || strings.Contains(s, "plat:plat:") {
			t.Errorf("%s summary = %q", id, s)
		}
	}
}

// F-0774 crit. 3: a card is like a question only when it holds every term of it
// or more than half: one stray word of three brings none. A card that answers
// what no note answers is still listed.
func TestAboutPackTakesNoCardForOneStrayWord(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		now := time.Now().UTC()
		if err := store.SaveFeature(o.clone, store.Feature{ID: "F-0008", Title: "Croissant lamination report", State: domain.StateDone, CreatedAt: now, UpdatedAt: now}); err != nil {
			o.t.Fatal(err)
		}
		o.write("content/features/F-0008/spec.md", "# Croissant lamination report\n\n## Problem\n\nButter melts.\n")
	})
	cards := func(q string) (ids []string) {
		for _, c := range aboutOf(t, r, q).Cards {
			ids = append(ids, c.ID)
		}
		return ids
	}
	if got := cards("sourdough kubernetes ingress"); len(got) != 0 {
		t.Errorf("one word of three: %v", got)
	}
	if got := cards("sourdough proofing ingress"); len(got) != 3 {
		t.Errorf("two words of three: %v", got)
	}
	p := aboutOf(t, r, "croissant lamination butter")
	if !p.Questions[0].Unanswered || len(p.Cards) != 1 || p.Cards[0].ID != "F-0008" {
		t.Errorf("a card no note stands for: %+v", p)
	}
}

// F-0774 crit. 3: an epic is no delivered card, with children or without.
func TestAboutPackListsNoEpic(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		now := time.Now().UTC()
		if err := store.SaveFeature(o.clone, store.Feature{ID: "E-0009", Title: "Croissant lamination epic", State: domain.StateDone, CreatedAt: now, UpdatedAt: now}); err != nil {
			o.t.Fatal(err)
		}
		o.write("content/features/E-0009/spec.md", "# Croissant lamination epic\n\n## Problem\n\nButter melts.\n")
	})
	if p := aboutOf(t, r, "croissant lamination butter"); len(p.Cards) != 0 {
		t.Fatalf("cards = %+v", p.Cards)
	}
}

// F-0774 crit. 5: a huge --budget cuts nothing.
func TestAboutPackHugeBudget(t *testing.T) {
	r := aboutRepo(t)
	r.Budget = math.MaxInt
	if p := aboutOf(t, r, "sourdough proofing"); len(p.Omitted) != 0 || len(p.Cards) != 3 {
		t.Fatalf("omitted = %v", p.Omitted)
	}
}

// F-0774 crit. 2, 5: a linked base's snippet is one clipped line, its ids
// named once.
func TestAboutBaseSummaryIsClipped(t *testing.T) {
	long := "see plat:N-0100 " + strings.Repeat("x", 6000)
	it := baseAboutItem(Base{LinkedBase: project.LinkedBase{Name: "plat"}}, index.EntityResult{Result: index.Result{EntityID: "plat:D-0001", Kind: "decision", Snippet: long}})
	if n := len([]rune(it.Summary)); n != baseLineMax+1 || !strings.HasPrefix(it.Summary, "see plat:N-0100 x") || !strings.HasSuffix(it.Summary, "…") {
		t.Fatalf("%d runes: %.40q", n, it.Summary)
	}
}

// F-0774 crit. 1, 6: a question covered only in part lists its two best
// answers, a covered one five; what the cut left out is not listed elsewhere
// and takes no place from another question.
func TestAboutPackShortensAPartialAnswer(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		for i := range 6 {
			o.rule(store.Note{ID: fmt.Sprintf("N-%04d", 301+i), Title: fmt.Sprintf("Webhook retries case %c", 'a'+i)})
		}
	})
	const partial, covered = "webhook retries kubernetes ingress", "webhook retries"
	alone := aboutOf(t, r, partial).Questions[0]
	if !alone.Partial || len(alone.Items) != 2 || len(alone.Elsewhere) != 0 {
		t.Fatalf("partial alone: %+v", alone)
	}
	if q := aboutOf(t, r, covered).Questions[0]; q.Partial || len(q.Items) != 5 {
		t.Fatalf("covered alone: %+v", q)
	}
	p := aboutOf(t, r, partial, covered)
	whole, part := p.Questions[0], p.Questions[1]
	if len(part.Items) != 2 || len(whole.Items) != 3 || !slices.Equal(whole.Elsewhere, aboutIDs(part.Items)) {
		t.Fatalf("partial = %v, covered = %v elsewhere %v", aboutIDs(part.Items), aboutIDs(whole.Items), whole.Elsewhere)
	}
}

// F-0774 crit. 3: a card's line has its state and only the measures taken.
func TestAboutCardLinePrintsOnlyMeasures(t *testing.T) {
	p := Precedent{ID: "F-0001", State: "done", Title: "Proofing timer"}
	for _, c := range []struct {
		rework *CostRework
		critic *CostCritic
		rounds []PrecedentRound
		want   string
	}{
		{nil, nil, nil, "F-0001 [done] Proofing timer"},
		{&CostRework{Total: 1}, nil, []PrecedentRound{{N: 1, Outcome: "win"}}, "F-0001 [done] Proofing timer — rework 1 · rounds lost 0"},
		{nil, &CostCritic{Majors: 2}, []PrecedentRound{{N: 1, Outcome: "loss"}}, "F-0001 [done] Proofing timer — critic majors 2 · rounds lost 1"},
	} {
		p.Rework, p.Critic, p.Rounds = c.rework, c.critic, c.rounds
		if got := cardLine(p); got != c.want {
			t.Errorf("line = %q, want %q", got, c.want)
		}
	}
}

// F-0774 crit. 3: up to three delivered cards per question, each card once,
// the best of each question first, then the seconds and the thirds; a card two
// questions rank takes one place, and the later one takes its next.
func TestAboutPackTakesThreeCardsPerQuestion(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		now := time.Now().UTC()
		for i, what := range []string{"report", "timer", "alarm", "sensor"} {
			id, title := fmt.Sprintf("F-%04d", 11+i), "Croissant lamination "+what
			if err := store.SaveFeature(o.clone, store.Feature{ID: id, Title: title, State: domain.StateDone, CreatedAt: now, UpdatedAt: now}); err != nil {
				o.t.Fatal(err)
			}
			o.write("content/features/"+id+"/spec.md", "# "+title+"\n\n## Problem\n\nButter melts.\n")
		}
	})
	cards := func(questions ...string) (ids []string) {
		for _, c := range aboutOf(t, r, questions...).Cards {
			ids = append(ids, c.ID)
		}
		return ids
	}
	const dough, butter, melting = "sourdough proofing", "croissant lamination", "croissant lamination butter"
	a, b := cards(dough), cards(butter)
	if len(a) != 3 || len(b) != 3 {
		t.Fatalf("alone: %v, %v", a, b)
	}
	if got, want := cards(dough, butter), []string{a[0], b[0], a[1], b[1], a[2], b[2]}; !slices.Equal(got, want) {
		t.Errorf("two subjects = %v, want %v", got, want)
	}
	got := cards(butter, melting)
	if len(got) != 4 || got[0] != b[0] || got[2] != b[1] || got[3] != b[2] || slices.Contains(b, got[1]) {
		t.Errorf("shared cards = %v, best of %q = %v", got, butter, b)
	}
}

// F-0774 crit. 3: tasks do not make an epic of a card; a child that is not a
// task does.
func TestAboutPackKeepsACardWithTasks(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		now := time.Now().UTC()
		for _, c := range []struct{ id, title, parent string }{
			{"F-0021", "Brioche glazing station", ""}, {"T-0022", "Brioche glazing brush", "F-0021"},
			{"F-0023", "Brioche glazing program", ""}, {"F-0024", "Brioche glazing nozzle", "F-0023"},
		} {
			if err := store.SaveFeature(o.clone, store.Feature{ID: c.id, Title: c.title, Parent: c.parent, State: domain.StateDone, CreatedAt: now, UpdatedAt: now}); err != nil {
				o.t.Fatal(err)
			}
			o.write("content/features/"+c.id+"/spec.md", "# "+c.title+"\n\n## Problem\n\nSugar burns.\n")
		}
	})
	var ids []string
	for _, c := range aboutOf(t, r, "brioche glazing").Cards {
		ids = append(ids, c.ID)
	}
	if !slices.Contains(ids, "F-0021") || slices.Contains(ids, "F-0023") {
		t.Fatalf("cards = %v, want the card with a task and not the one with a feature child", ids)
	}
}

// ryeRepo adds, to the bakery, a subject no note answers: two references, two
// open cards, a delivered card and a work.
func ryeRepo(t *testing.T) AboutRequest {
	t.Helper()
	return aboutRepo(t, func(o linkedOwner) {
		now := time.Now().UTC()
		must := func(err error) {
			if err != nil {
				o.t.Fatal(err)
			}
		}
		for _, id := range []string{"R-0011", "R-0012"} {
			must(store.SaveReference(o.clone, store.Reference{ID: id, Title: "Rye levain atlas " + id, State: domain.ReferenceCurrent, CreatedAt: now}))
			o.write("content/references/"+id+".md", "# Rye levain atlas "+id+"\n\nA book.\n")
		}
		for id, st := range map[string]domain.FeatureState{"F-0031": domain.StateCandidate, "F-0032": domain.StateInDevelopment, "F-0033": domain.StateDone} {
			must(store.SaveFeature(o.clone, store.Feature{ID: id, Title: "Rye levain logger " + id, State: st, CreatedAt: now, UpdatedAt: now}))
			o.write("content/features/"+id+"/spec.md", "# Rye levain logger "+id+"\n\n## Problem\n\nNobody writes it down.\n")
		}
		must(store.SaveWork(o.clone, store.Work{ID: "W-0001", Title: "Rye levain cleanup", State: domain.WorkActive, Actor: "agent", CreatedAt: now, UpdatedAt: now}))
	})
}

func titleIDs(p AboutPack) (ids []string) {
	for _, x := range p.Titles {
		ids = append(ids, x.ID)
	}
	return ids
}

// F-0774 crit. 3: up to three titles of what the search shows and the package
// does not carry, the open cards first, never a work.
func TestAboutPackAddsTitlesOfTheSearch(t *testing.T) {
	p := aboutOf(t, ryeRepo(t), "rye levain")
	ids := titleIDs(p)
	if len(ids) != 3 || !slices.Equal(slices.Sorted(slices.Values(ids[:2])), []string{"F-0031", "F-0032"}) || !strings.HasPrefix(ids[2], "R-00") {
		t.Fatalf("titles = %v, want the two open cards and one reference; no delivered card, no work:\n%s", ids, p.Text())
	}
	at := slices.IndexFunc(p.Titles, func(x AboutTitle) bool { return x.ID == "F-0031" })
	if got, want := p.Titles[at], (AboutTitle{ID: "F-0031", Kind: "feature", State: "candidate", Title: "Rye levain logger F-0031"}); got != want {
		t.Errorf("title = %+v, want %+v", got, want)
	}
	text := p.Text()
	for _, want := range []string{"\n## more the search shows, titles only (read one: cerne show <id>)\n", "\nF-0031 [candidate] Rye levain logger F-0031\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "## more the search shows") < strings.Index(text, "## delivered cards like this") {
		t.Errorf("the titles come after the cards:\n%s", text)
	}
}

// F-0774 crit. 3: each title once; the later question gives its place to its
// next line, and the lines alternate between the questions.
func TestAboutPackListsEachTitleOnce(t *testing.T) {
	r := ryeRepo(t)
	first := titleIDs(aboutOf(t, r, "rye levain"))
	both := titleIDs(aboutOf(t, r, "rye levain", "levain rye"))
	if len(first) != 3 || len(both) != 4 || both[0] != first[0] || both[2] != first[1] || both[3] != first[2] || slices.Contains(first, both[1]) {
		t.Fatalf("one question %v, two %v", first, both)
	}
}

// F-0774 crit. 3: only the lines the search prints by default feed the titles,
// not the rest of what was read for cards.
func TestAboutPackTitlesComeFromTheShownLines(t *testing.T) {
	r := aboutRepo(t, func(o linkedOwner) {
		now := time.Now().UTC()
		for i := range 12 {
			id := fmt.Sprintf("R-%04d", 21+i)
			if err := store.SaveReference(o.clone, store.Reference{ID: id, Title: "Spelt autolyse", State: domain.ReferenceCurrent, CreatedAt: now}); err != nil {
				o.t.Fatal(err)
			}
			o.write("content/references/"+id+".md", "# Spelt autolyse\n\nA book.\n")
		}
		if err := store.SaveFeature(o.clone, store.Feature{ID: "F-0041", Title: "Oven rota", State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now}); err != nil {
			o.t.Fatal(err)
		}
		o.write("content/features/F-0041/spec.md", "# Oven rota\n\n## Problem\n\nThe spelt autolyse waits for the oven.\n")
	})
	if ids := titleIDs(aboutOf(t, r, "spelt autolyse")); len(ids) != 3 || slices.Contains(ids, "F-0041") {
		t.Fatalf("titles = %v, want three references: the open card is past what the search prints", ids)
	}
}

// F-0774 crit. 5: the titles are the first the budget cuts, with their count.
func TestAboutPackCutsTheTitlesFirst(t *testing.T) {
	r := ryeRepo(t)
	whole := aboutOf(t, r, "rye levain")
	r.Budget = (len(whole.Text())+3)/4 - 1
	p := aboutOf(t, r, "rye levain")
	if len(p.Titles) >= len(whole.Titles) || len(p.Cards) != len(whole.Cards) || !strings.Contains(p.Text(), "Left out by --budget: ") ||
		!strings.Contains(p.Text(), "search title") {
		t.Fatalf("budget %d:\n%s", r.Budget, p.Text())
	}
	r.Budget = 1
	if text := aboutOf(t, r, "rye levain").Text(); !strings.Contains(text, "1 delivered card, 3 search titles.") {
		t.Fatalf("text:\n%s", text)
	}
}

// F-0774 crit. 3: a line of something with no state prints no empty brackets.
func TestAboutPackTitleWithNoState(t *testing.T) {
	p := AboutPack{Titles: []AboutTitle{{ID: "Q-0001", Kind: "question", Title: "Where does the time go?"}}}
	if text := p.Text(); !strings.Contains(text, "\nQ-0001 Where does the time go?\n") {
		t.Fatalf("text:\n%s", text)
	}
}
