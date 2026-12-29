package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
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
		if !strings.Contains(p.Text(), "## kubernetes ingress certificates\nNothing in force answers this question: the project has not recorded it.\n") {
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

// F-0774 crit. 3: apart, up to three delivered cards, no epic, none still in
// development.
func TestAboutPackShowsDeliveredCards(t *testing.T) {
	p := aboutOf(t, aboutRepo(t), "sourdough proofing")
	var ids []string
	for _, c := range p.Cards {
		ids = append(ids, c.ID)
		if !strings.Contains(c.Line, c.ID) || !strings.Contains(c.Line, "rework") {
			t.Errorf("line: %q", c.Line)
		}
	}
	if len(ids) != 3 || slices.Contains(ids, "F-0003") || slices.Contains(ids, "E-0004") {
		t.Fatalf("cards = %v", ids)
	}
	if !strings.Contains(p.Text(), "\n## delivered cards like this (read one: cerne show <id>)\n") {
		t.Fatalf("text:\n%s", p.Text())
	}
}
