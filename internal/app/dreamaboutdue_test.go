package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamCard is a delivered card whose title and spec say text.
func dreamCard(t *testing.T, repo, proj, id, title, text string, informs ...string) {
	t.Helper()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		dir := filepath.Dir(FeatureDocPath(repo, id, "spec.md"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(FeatureDocPath(repo, id, "spec.md"), []byte("# "+title+"\n\n"+text+"\n"), 0o644); err != nil {
			return "", err
		}
		return "cerne: seed card", store.SaveFeature(repo, store.Feature{ID: id, Title: title, State: domain.StateDone})
	}); err != nil {
		t.Fatal(err)
	}
}

// F-0820 crit. 5: the request says of each note why it is there, each card with
// its title, and asks for the condition and the gist a note lacks.
func TestDueRequestSaysWhyEachNoteIsThere(t *testing.T) {
	repo, proj, cache := dueFixture(t)
	dreamCard(t, repo, proj, "F-0001", "Card one", "x")
	dreamCard(t, repo, proj, "F-0005", "Card five", "x")
	dreamCard(t, repo, proj, "F-0007", "Card seven", "x")
	bare := queueNotes("N-0004")
	bare[0].Gist = ""
	seedNotes(t, repo, proj, bare...)
	h, n, s := answerSides(nil, nil, []string{"N-0004"}) // a star is a help too (F-0824)
	ev, err := feedbackEvent("F-0007", h, n, s, nil, "local", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dueSeed(t, repo, proj, ev)
	_, request, _ := dueBuild(t, repo, proj, cache)
	for _, want := range []string{
		"noise at its moment on F-0001 (Card one), F-0002", "Missed on: F-0005, F-0006",
		"missed on F-0005 (Card five), F-0006", "helped on F-0007 (Card seven)",
		"It does not say when it holds yet: propose its condition in \"when\", and its \"gist\"",
		`{"kind": "left_out", "target": "N-0001"`, "about:<word>",
	} {
		if !strings.Contains(request, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	if strings.Contains(request, "say that these ones arrive where they do not serve") {
		t.Error("the opening still says every note was in the wrong place")
	}
}

// F-0820 crit. 6: the whole pass teaches about: too.
func TestWholePassTeachesAbout(t *testing.T) {
	repo, proj, cache := dueFixture(t)
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parts[0], "about:<word>") {
		t.Error("the whole pass does not teach about:")
	}
}

// aboutFilter is what the filters make of one trigger proposal of target.
func aboutFilter(t *testing.T, repo, proj, cache, target, lists string) (when []string, dropped map[string][]string, refused string) {
	t.Helper()
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kept, dropped, said, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, triggerRaw(target, lists+`"gist":"g",`)))
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) == 1 && kept[0].NewWhen != nil {
		when = *kept[0].NewWhen
	}
	return when, dropped, strings.Join(said, "\n")
}

// F-0820 crit. 6, 7: an about: comes in beside the condition, in a fixed order;
// one the rules refuse leaves alone, with the word and why.
func TestDreamTakesAbout(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0004", Title: "Term", Reason: "term body", Gist: "t", Components: []string{domain.GlossaryComponent}},
		store.Note{ID: "N-0005", Title: "Echo", Reason: "echo body", Gist: "e"},
		store.Note{ID: "N-0006", Title: "Foxtrot", Reason: "foxtrot body", Gist: "f"})
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		seedDone(t, repo, 20, func(i int) string { return map[bool]string{true: "release work", false: "other"}[i < 4] })
		return "cerne: delivered", nil
	}); err != nil {
		t.Fatal(err)
	}
	dreamCard(t, repo, proj, "F-9001", "Board", "kanban only")
	h, n, s := answerSides(nil, nil, []string{"N-0005"})
	ev, err := feedbackEvent("F-9001", h, n, s, nil, "local", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dueSeed(t, repo, proj, ev)

	const edit = "edit:internal/cli/a.go"
	when, dropped, refused := aboutFilter(t, repo, proj, cache, "N-0006", `"when":["`+edit+`","about:Trello,jira"],`)
	if !slices.Equal(when, []string{edit, "about:jira,trello"}) || refused != "" {
		t.Fatalf("when %v, dropped %v, refused %q", when, dropped, refused)
	}
	for name, c := range map[string]struct {
		target, lists string
		want          []string
		said          []string
	}{
		"short":    {"N-0006", `"when":["` + edit + `","about:ci"],`, []string{edit}, []string{"N-0006", `"ci"`, "letters"}},
		"common":   {"N-0006", `"when":["` + edit + `","about:release"],`, []string{edit}, []string{"N-0006", `"release"`, "delivered cards"}},
		"always":   {"N-0006", `"when":["always","about:jira"],`, []string{"always"}, []string{"N-0006", "jira", "every card"}},
		"subject":  {"N-0006", `"when":["subject","about:jira"],`, []string{"subject"}, []string{"N-0006", "jira", "subject"}},
		"glossary": {"N-0004", `"when":["` + edit + `","about:jira"],`, []string{edit}, []string{"N-0004", "jira", "glossary"}},
		"helped":   {"N-0005", `"when":["` + edit + `","about:jira"],`, []string{edit}, []string{"N-0005", "jira", "F-9001"}},
	} {
		when, dropped, refused := aboutFilter(t, repo, proj, cache, c.target, c.lists)
		if !slices.Equal(when, c.want) {
			t.Errorf("%s: when %v, dropped %v", name, when, dropped)
		}
		for _, w := range c.said {
			if !strings.Contains(refused, w) {
				t.Errorf("%s: refused %q lacks %q", name, refused, w)
			}
		}
	}
}

// F-0820 crit. 6: the about: a note has stays, unless a card missed the note:
// then the answer may swap it, or take it out by not repeating it.
func TestDreamAboutOfAMissedNote(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	seedNotes(t, repo, proj, store.Note{ID: "N-0006", Title: "Foxtrot", Reason: "foxtrot body", Gist: "f", When: []string{"edit:internal/cli/**", "about:trello,jira"}})
	const glob = "edit:internal/cli/**"
	dueSeed(t, repo, proj, dueAnswer(1, "F-9101", "noise", "N-0006", "link"))
	if when, _, _ := aboutFilter(t, repo, proj, cache, "N-0006", `"when":["`+glob+`","edit:internal/app/**"],`); !slices.Equal(when, []string{glob, "edit:internal/app/**", "about:trello,jira"}) {
		t.Fatalf("not missed: %v", when)
	}
	dueSeed(t, repo, proj, dreamEv(dueDay(2), "F-9102", eventLearningsTriaged, map[string]string{"covered_by": "N-0006"}))
	for name, c := range map[string]struct {
		lists string
		want  []string
	}{
		"swapped":         {`"when":["` + glob + `","about:asana"],`, []string{glob, "about:asana"}},
		"taken out":       {`"when":["` + glob + `"],`, []string{glob}},
		"same, reordered": {`"when":["` + glob + `","edit:internal/app/**","about:jira,trello"],`, []string{glob, "edit:internal/app/**", "about:trello,jira"}},
		"refused stays":   {`"when":["` + glob + `","edit:internal/app/**","about:ci"],`, []string{glob, "edit:internal/app/**", "about:trello,jira"}},
	} {
		if when, dropped, _ := aboutFilter(t, repo, proj, cache, "N-0006", c.lists); !slices.Equal(when, c.want) {
			t.Errorf("%s: %v, dropped %v", name, when, dropped)
		}
	}
}

// F-0820 crit. 7: on a missed note, always or subject proposed with a refused
// about: lose the about: alone, and the old one does not come back against them.
func TestDreamAlwaysOnAMissedNoteLosesOnlyTheAbout(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	seedNotes(t, repo, proj, store.Note{ID: "N-0006", Title: "Foxtrot", Reason: "foxtrot body", Gist: "f", When: []string{"edit:internal/cli/**", "about:trello,jira"}})
	dueSeed(t, repo, proj, dreamEv(dueDay(2), "F-9102", eventLearningsTriaged, map[string]string{"covered_by": "N-0006"}))
	for _, cond := range []string{"always", "subject"} {
		for _, about := range []string{"about:asana", "about:jira,trello"} {
			when, dropped, refused := aboutFilter(t, repo, proj, cache, "N-0006", `"when":["`+cond+`","`+about+`"],`)
			if !slices.Equal(when, []string{cond}) || !strings.Contains(refused, "N-0006") {
				t.Errorf("%s %s: %v, dropped %v, refused %q", cond, about, when, dropped, refused)
			}
		}
	}
}

// F-0820 crit. 6: a card counts where the condition would have fired only when
// it, or the file or command that matched, deals with the subject.
func TestFiredInKeepsTheSubject(t *testing.T) {
	repo, proj, _ := triggerFixture(t)
	dreamCard(t, repo, proj, "F-9001", "Board", "about jira")
	dreamCard(t, repo, proj, "F-9002", "Board", "nothing")
	dreamCard(t, repo, proj, "F-9003", "Board", "nothing")
	dreamCard(t, repo, proj, "F-9004", "Board", "nothing")
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		n, err := store.LoadNote(repo, "N-0003")
		if err != nil {
			return "", err
		}
		n.Informs = []string{"F-9004"}
		return "cerne: link", store.SaveNote(repo, n)
	}); err != nil {
		t.Fatal(err)
	}
	edit := func(path string) cost.Actions { return cost.Actions{Edits: []cost.Edit{{Path: path}}} }
	acts := map[string]cost.Actions{"F-9001": edit("a/x.go"), "F-9002": edit("a/x.go"), "F-9003": edit("a/jira.go"), "F-9004": edit("a/x.go"), "F-9005": edit("b/x.go")}
	got := firedIn(repo, "N-0003", []string{"edit:a/**", "about:jira"}, []string{"F-9001", "F-9002", "F-9003", "F-9004", "F-9005", "F-9006"}, acts, newCardReads(repo).subject)
	if got == nil || got.Cards != 5 || got.Matched != 3 || got.NoRecord != 1 {
		t.Fatalf("fired = %+v, want 3 of 5 and one with no record", got)
	}
}

// F-0820 crit. 7: the accept checks the subject again against who the note
// helped since.
func TestAcceptChecksTheSubjectAgain(t *testing.T) {
	repo, proj, cache := triggerFixture(t)
	seedNotes(t, repo, proj, store.Note{ID: "N-0006", Title: "Foxtrot", Reason: "foxtrot body", Gist: "f"})
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, triggerRaw("N-0006", `"when":["edit:internal/cli/a.go","about:jira"],`)), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, why := DreamStale(repo, proj, got.Queued[0]); why != "" {
		t.Fatalf("stale before: %s", why)
	}
	dreamCard(t, repo, proj, "F-9001", "Board", "kanban only")
	dueSeed(t, repo, proj, dueAnswer(1, "F-9001", "helped", "N-0006", "link"))
	if _, why := DreamStale(repo, proj, got.Queued[0]); why != DreamStaleHelped {
		t.Fatalf("stale = %q, want %q", why, DreamStaleHelped)
	}
}
