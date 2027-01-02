package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// timedNote is N-0001 with the conditions given, and its answers: noise from a
// card per context list in noise, a help in the context given.
func timedNote(t *testing.T, when []string, help string, noise ...string) (repo string, n store.Note) {
	t.Helper()
	_, repo = ctxCutFixture(t)
	n = store.Note{ID: "N-0001", Title: "Alpha", State: domain.NoteActive, When: when, CreatedAt: ccAt(0), UpdatedAt: ccAt(0)}
	if err := store.SaveNote(repo, n); err != nil {
		t.Fatal(err)
	}
	for i, ctx := range noise {
		answerIn(t, repo, []string{"F-0101", "F-0102", "F-0103"}[i], 1+i, "", n.ID, map[string][]string{n.ID: {ctx}})
	}
	if help != "" {
		answerIn(t, repo, "F-0201", 9, n.ID, "", map[string][]string{n.ID: {help}})
	}
	return repo, n
}

// Row 6 counts only the noise at the note's moment, and all of it for a note
// with no moment; one help frees the note, however it came. The average takes
// every noise, as before.
//
// F-0825 crit. 2, 3, 7
func TestRejectedByNoiseAtItsMoment(t *testing.T) {
	edit := []string{"edit:a/**"}
	for name, tc := range map[string]struct {
		when    []string
		help    string
		noise   []string
		cited   []string // the cards that hold it; none: it is not held
		average float64
	}{
		"two before":                    {edit, "", []string{"link", "component:cli"}, nil, 2.25},
		"two at the moment":             {edit, "", []string{"edit:a/x", "bash:make"}, []string{"F-0101", "F-0102"}, 2.25},
		"one of each":                   {edit, "", []string{"prompt", "edit:a/x"}, nil, 2.25},
		"two at the moment, one before": {edit, "", []string{"edit:a/x", "link", "edit:a/x"}, []string{"F-0101", "F-0103"}, 2},
		"two at the moment, helped by the package": {edit, "link", []string{"edit:a/x", "edit:a/x"}, nil, 14.0 / 5},
		"an older answer by path":                  {edit, "", []string{"path:a/x", "path:a/x"}, nil, 2.25},
		"an older answer by command":               {edit, "", []string{"bash", "bash"}, []string{"F-0101", "F-0102"}, 2.25},
		"the agent looked for it":                  {edit, "", []string{"search", "search"}, nil, 2.25},
		"no moment":                                {nil, "", []string{"link", "component:cli"}, []string{"F-0101", "F-0102"}, 2.25},
	} {
		repo, n := timedNote(t, tc.when, tc.help, tc.noise...)
		got := NoteStandingOf(repo, n)
		if !slices.Equal(got.RejectedBy, tc.cited) {
			t.Errorf("%s: held by %v, want %v", name, got.RejectedBy, tc.cited)
		}
		if r := rating(t, repo, n.ID); r.rejected() != (tc.cited != nil) {
			t.Errorf("%s: row 6 holds = %v", name, r.rejected())
		} else if avg, _ := r.average(); avg != tc.average {
			t.Errorf("%s: average %v, want %v", name, avg, tc.average)
		}
	}
}

// The rules to change are the ones noise at their moment calls noise, and the
// cards named are the ones that count.
//
// F-0825 crit. 5
func TestNoisyRulesByNoiseAtTheirMoment(t *testing.T) {
	_, repo := ctxCutFixture(t)
	for _, id := range []string{"N-0001", "N-0002", "N-0003"} {
		n := store.Note{ID: id, Title: id, State: domain.NoteActive, Components: []string{domain.ConventionComponent}, CreatedAt: ccAt(0), UpdatedAt: ccAt(0)}
		if id != "N-0003" {
			n.When = []string{"edit:a/**"}
		}
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct{ card, early, timed string }{{"F-0101", "link", "edit:a/x"}, {"F-0102", "link", "edit:a/x"}, {"F-0103", "link", "link"}} {
		answerIn(t, repo, c.card, 1+i, "", "N-0001,N-0002,N-0003",
			map[string][]string{"N-0001": {c.early}, "N-0002": {c.timed}, "N-0003": {"link"}})
	}
	got := map[string][]string{}
	for _, r := range noisyRules(repo) {
		got[r.ID] = r.Noise
	}
	if len(got) != 2 || !slices.Equal(got["N-0002"], []string{"F-0101", "F-0102"}) || len(got["N-0003"]) != 3 {
		t.Errorf("noisy rules = %v", got)
	}
}

// An edit: context reads as the file it names: a change that takes the note out
// of the file it helped on stays refused, and the card's record keeps path:.
//
// F-0825 crit. 1
func TestEditContextReadsAsTheFile(t *testing.T) {
	helped := []ContextFeedback{{Context: "edit:a/x.go", Helped: 1}}
	when := []string{"edit:a/**"}
	for name, to := range map[string]struct {
		when  []string
		takes bool
	}{"the file leaves": {[]string{"edit:b/**"}, true}, "no condition": {nil, true}, "the file stays": {[]string{"edit:a/x.go"}, false}} {
		if got := takesHelped(helped, nil, when, to.when, nil, nil); got != to.takes {
			t.Errorf("%s: takes = %v", name, got)
		}
	}
	known := func(string) bool { return true }
	if got := recordContext("edit:a/x.go", nil, nil, known); got != "path:a/x.go" {
		t.Errorf("record = %q", got)
	}
}

// The short pass says apart the cards where the noise was at the note's moment
// and before it, and both passes say what each one asks.
//
// F-0825 crit. 6
func TestDreamRequestsSayWhenTheNoiseCame(t *testing.T) {
	repo, proj, cache := dueFixture(t)
	_, request, _ := dueBuild(t, repo, proj, cache)
	if !strings.Contains(request, ": noise at its moment on F-0001, F-0002; noise before its moment on F-0004; helped on F-0003\n") {
		t.Errorf("the line does not separate them:\n%s", request)
	}
	if !strings.Contains(request, "Noise before its moment is listed there and did not put it here") {
		t.Error("the request says the noise before the moment put the note in the pass")
	}
	_, whole, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{request, whole[0]} {
		for _, want := range []string{"Noise at its moment", "narrow it", "Noise before its moment", "neither the condition nor the components"} {
			if !strings.Contains(text, want) {
				t.Errorf("the request lacks %q", want)
			}
		}
		// No other sentence asks for a change over noise that came before the moment.
		for _, sentence := range strings.FieldsFunc(text, func(r rune) bool { return r == '.' || r == '\n' }) {
			if strings.Contains(sentence, "Propose") && strings.Contains(sentence, "noise") && !strings.Contains(sentence, "noise at its moment") {
				t.Errorf("asks for a change over any noise: %q", sentence)
			}
		}
	}
}
