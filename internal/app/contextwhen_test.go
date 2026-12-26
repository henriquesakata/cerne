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

// setWhen gives note id its conditions and rebuilds the index.
func setWhen(t *testing.T, repo string, when map[string][]string) {
	t.Helper()
	for id, w := range when {
		n, err := store.LoadNote(repo, id)
		if err != nil {
			n = store.Note{ID: id, Title: "Rule " + id, State: domain.NoteActive, CreatedAt: time.Now().UTC()}
		}
		n.When = w
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := index.Rebuild(repo, filepath.Join(filepath.Dir(repo), "index.db"), time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func demandOf(p TaskPack, command string) (OnDemand, bool) {
	i := slices.IndexFunc(p.OnDemand, func(o OnDemand) bool { return strings.HasPrefix(o.Command, command) })
	if i < 0 {
		return OnDemand{}, false
	}
	return p.OnDemand[i], true
}

// F-0748 crit. 8, 10 and 11: a note only for its subject is counted, not listed
// by a shared component; linked, it still comes; a note with no condition comes
// as before.
func TestTaskContextCountsTheSubjectNotes(t *testing.T) {
	repo := contextFixture(t)
	setWhen(t, repo, map[string][]string{"N-0006": {"subject"}, "N-0001": {"subject"}, "N-0007": {"bash:git tag"}})
	p, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	got := ringIDs(p.Items)
	if slices.ContainsFunc(got, func(r ringID) bool { return r.ID == "N-0006" }) {
		t.Errorf("the subject note is listed: %v", got)
	}
	for _, want := range []ringID{{"a", "N-0001"}, {"c", "N-0008"}, {"c", "N-0011"}} {
		if !slices.Contains(got, want) {
			t.Errorf("%v is missing: %v", want, got)
		}
	}
	o, ok := demandOf(p, "cerne note list --when subject")
	if !ok || o.Count != 1 || o.Command != "cerne note list --when subject --component cli,hooks" {
		t.Errorf("on demand = %+v", p.OnDemand)
	}
	if !strings.Contains(p.Text(), "notes only for who looks for their subject: 1 — cerne note list --when subject --component cli,hooks\n") {
		t.Errorf("the package does not count it:\n%s", p.Text())
	}
}

// F-0748 crit. 9 and 11: a note of a file comes by a shared component until the
// card, or its epic, has a plan; then it is counted, and the file brings it.
func TestTaskContextFileNotesLeaveWithThePlan(t *testing.T) {
	repo := contextFixture(t)
	setWhen(t, repo, map[string][]string{"N-0007": {"edit:ui/src/**", "bash:npx vitest"}, "N-0003": {"edit:internal/hooks/**"}})
	f, err := store.LoadFeature(repo, "F-0020") // no plan
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"cli"}
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	p, err := TaskContext(repo, "F-0020", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ringIDs(p.Items), ringID{"c", "N-0007"}) {
		t.Errorf("no plan yet: %v", ringIDs(p.Items))
	}
	if _, ok := demandOf(p, "cerne note list --when edit"); ok {
		t.Errorf("no plan yet, and it is counted too: %+v", p.OnDemand)
	}
	if p, err = TaskContext(repo, "T-0002", DefaultContextBudget); err != nil {
		t.Fatal(err)
	}
	got := ringIDs(p.Items)
	if slices.Contains(got, ringID{"c", "N-0007"}) || !slices.Contains(got, ringID{"b", "N-0003"}) {
		t.Errorf("with a plan: %v", got)
	}
	if o, ok := demandOf(p, "cerne note list --when edit"); !ok || o.Count != 1 {
		t.Errorf("on demand = %+v", p.OnDemand)
	}
}

// F-0748, erratum 1 (criterion 15): the rules of every card come to any card, one line each,
// with a ceiling and the count of the rest; no noise answer and no budget takes
// them out, and a linked one keeps its body.
func TestTaskContextBringsTheRulesOfEveryCard(t *testing.T) {
	repo := contextFixture(t)
	when := map[string][]string{"N-0001": {"always"}, "N-0006": {"always"}}
	for i := range alwaysMax {
		when[fmt.Sprintf("N-01%02d", i)] = []string{"always"}
	}
	setWhen(t, repo, when)
	for _, budget := range []int{DefaultContextBudget, 1} {
		p, err := TaskContextCut(repo, "F-0020", budget, packCutOf([]string{"N-0006"}, nil)) // shares nothing with them
		if err != nil {
			t.Fatal(err)
		}
		var rules []string
		for _, it := range p.Items {
			if it.Ring == "f" {
				rules = append(rules, it.ID)
			}
		}
		if len(rules) != alwaysMax || !slices.Contains(rules, "N-0006") {
			t.Errorf("budget %d: rules = %v", budget, rules)
		}
		if p.AlwaysMore != 2 || !strings.Contains(p.Text(), "2 more hold in every card: cerne note list --when always\n") {
			t.Errorf("budget %d: %d more:\n%s", budget, p.AlwaysMore, p.Text())
		}
	}
	p, err := TaskContext(repo, "T-0002", DefaultContextBudget)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Items, func(it ContextItem) bool { return it.ID == "N-0001" })
	if i < 0 || p.Items[i].Ring != "a" || p.Items[i].Body == "" {
		t.Errorf("the linked rule lost its body: %v", ringIDs(p.Items))
	}
}

// F-0748 crit. 7: a note helped there when a delivered card said so of a
// context the caller takes.
func TestNotesThatHelped(t *testing.T) {
	repo := contextFixture(t)
	say := func(card, helped, contexts string) {
		ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": helped, "noise": "", "contexts": contexts}, "agent")
		if err := store.AppendEvent(repo, ev); err != nil {
			t.Fatal(err)
		}
	}
	say("F-0009", "N-0001,N-0002", `{"N-0001":["bash:git tag"],"N-0002":["component:cli"]}`)
	got := NotesThatHelped(repo, func(c string) bool { return c == "bash:git tag" })
	if !got["N-0001"] || got["N-0002"] {
		t.Errorf("got %v", got)
	}
}
