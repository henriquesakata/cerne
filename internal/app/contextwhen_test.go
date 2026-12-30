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

// momentFixture gives N-0007 (component cli) a file and a command, N-0006
// (hooks) a command and N-0003, which a cited path brings, a file; F-0020 is a
// card on cli with no plan, T-0002 one on cli and hooks with a plan.
func momentFixture(t *testing.T) string {
	t.Helper()
	repo := contextFixture(t)
	setWhen(t, repo, map[string][]string{"N-0007": {"edit:ui/src/**", "bash:npx vitest"}, "N-0006": {"bash:git tag"}, "N-0003": {"edit:internal/hooks/**"}})
	f, err := store.LoadFeature(repo, "F-0020")
	if err != nil {
		t.Fatal(err)
	}
	f.Components = []string{"cli"}
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	return repo
}

// F-0799 crit. 1, 3, 4 and 5: a shared component does not bring a note of a file
// or of a command, with or without a plan; it is counted under each command
// that lists it, never named. A cited path, a link and a note with no condition
// bring theirs as before.
func TestTaskContextNotesWaitForTheirMoment(t *testing.T) {
	repo := momentFixture(t)
	for _, tc := range []struct {
		card, comps string
		bash        int
		want        []ringID
	}{
		{"F-0020", "cli", 1, []ringID{{"c", "N-0008"}, {"c", "N-0011"}}},
		{"T-0002", "cli,hooks", 2, []ringID{{"a", "N-0001"}, {"b", "N-0003"}, {"c", "N-0008"}, {"c", "N-0011"}}},
	} {
		p, err := TaskContext(repo, tc.card, DefaultContextBudget)
		if err != nil {
			t.Fatal(err)
		}
		got := ringIDs(p.Items)
		for _, want := range tc.want {
			if !slices.Contains(got, want) {
				t.Errorf("%s: %v is missing: %v", tc.card, want, got)
			}
		}
		text := p.Text()
		for _, id := range []string{"N-0006", "N-0007"} {
			if strings.Contains(text, id) {
				t.Errorf("%s names %s, which waits:\n%s", tc.card, id, text)
			}
		}
		if len(p.LeftOut) != 0 {
			t.Errorf("%s: a note that waits is no cut: %+v", tc.card, p.LeftOut)
		}
		for _, line := range []string{
			"notes that come when their file is edited: 1 — cerne note list --when edit --component " + tc.comps + "\n",
			fmt.Sprintf("notes that come when their command runs: %d — cerne note list --when bash --component %s\n", tc.bash, tc.comps),
		} {
			if !strings.Contains(text, line) {
				t.Errorf("%s: no %q:\n%s", tc.card, line, text)
			}
		}
	}
}

// F-0799 crit. 2: what helped a delivered card in the component that would
// bring it still comes by it, and a later noise answer still cuts it; help in
// another component proves nothing here.
func TestTaskContextKeepsTheMomentNoteThatHelped(t *testing.T) {
	repo := momentFixture(t)
	helped := []NoteContext{{Note: "N-0007", Context: "component:cli"}, {Note: "N-0006", Context: "component:cli"}}
	p, err := TaskContextCut(repo, "T-0002", DefaultContextBudget, packCutOf(nil, nil, helped...))
	if err != nil {
		t.Fatal(err)
	}
	got := ringIDs(p.Items)
	if !slices.Contains(got, ringID{"c", "N-0007"}) || slices.Contains(got, ringID{"c", "N-0006"}) {
		t.Errorf("items = %v", got)
	}
	if o, ok := demandOf(p, "cerne note list --when bash"); !ok || o.Count != 1 || o.Listed != 1 {
		t.Errorf("counted and listed are what the command lists: %+v", p.OnDemand)
	}
	if p, err = TaskContextCut(repo, "T-0002", DefaultContextBudget, packCutOf([]string{"N-0007"}, nil, helped...)); err != nil {
		t.Fatal(err)
	}
	if len(p.LeftOut) != 1 || p.LeftOut[0].ID != "N-0007" {
		t.Errorf("left out = %+v", p.LeftOut)
	}
}

// F-0799 crit. 3 and 5: the text still brings a note that waits, but not one
// that noise rejects, and that one is no cut to name either.
func TestTaskContextTextBringsAMomentNote(t *testing.T) {
	repo := momentFixture(t)
	n, err := store.LoadNote(repo, "N-0009") // the one the index ranks for T-0002
	if err != nil {
		t.Fatal(err)
	}
	n.Components = []string{"cli"}
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
	setWhen(t, repo, map[string][]string{"N-0009": {"bash:cerne context"}})
	for _, tc := range []struct {
		cut  PackCut
		want bool
	}{{PackCut{}, true}, {packCutOf([]string{"N-0009"}, nil), false}} {
		p, err := TaskContextCut(repo, "T-0002", DefaultContextBudget, tc.cut)
		if err != nil {
			t.Fatal(err)
		}
		if got := ringIDs(p.Items); slices.Contains(got, ringID{"d", "N-0009"}) != tc.want {
			t.Errorf("by the text, want %v: %v", tc.want, got)
		}
		if len(p.LeftOut) != 0 {
			t.Errorf("left out = %+v", p.LeftOut)
		}
	}
}

// F-0799 crit. 6: with every note asked for, nothing waits, before the budget
// cuts, and the text still brings what it brought.
func TestTaskContextAllHoldsNoNoteBack(t *testing.T) {
	repo := momentFixture(t)
	p, err := TaskContextCut(repo, "T-0002", DefaultContextBudget, PackCut{All: true})
	if err != nil {
		t.Fatal(err)
	}
	got := ringIDs(p.Items)
	for _, want := range []ringID{{"c", "N-0006"}, {"c", "N-0007"}, {"d", "N-0009"}} {
		if !slices.Contains(got, want) {
			t.Errorf("%v is missing: %v", want, got)
		}
	}
	for _, kind := range []string{"edit", "bash"} {
		if o, ok := demandOf(p, "cerne note list --when "+kind); ok && o.Count != 0 {
			t.Errorf("%s: listed and counted too: %+v", kind, o)
		}
	}
	if p, err = TaskContextCut(repo, "T-0002", 1, PackCut{All: true}); err != nil {
		t.Fatal(err)
	}
	if o, ok := demandOf(p, "cerne note list --when bash"); !ok || o.Count != 2 || p.Omitted["c"] == 0 {
		t.Errorf("the budget cut them back to the count: %+v, omitted %v", p.OnDemand, p.Omitted)
	}
}

// F-0799 crit. 7: the index still returns the notes that wait, marked, so its
// caller reads the history once and then decides.
func TestTaskIndexMarksTheNotesThatWait(t *testing.T) {
	repo := momentFixture(t)
	items, err := TaskIndex(repo, "T-0002", nil)
	if err != nil {
		t.Fatal(err)
	}
	cut := packCutOf(nil, nil, NoteContext{Note: "N-0007", Context: "component:cli"})
	var none, one []string
	for _, it := range items {
		if (PackCut{}).Waits(it) {
			none = append(none, it.ID)
		}
		if cut.Waits(it) {
			one = append(one, it.ID)
		}
	}
	slices.Sort(none)
	if !slices.Equal(none, []string{"N-0006", "N-0007"}) || !slices.Equal(one, []string{"N-0006"}) {
		t.Errorf("wait: %v, and %v once N-0007 helped", none, one)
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
