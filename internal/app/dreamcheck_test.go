package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0736 crit. 1, 2: the request of the pass over the notes offers "check" with
// every field of it, and says what does not qualify.
func TestBuildDreamNotes_OffersTheCheckKind(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"})
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"- check: ", `"rule": `, `"how": "test", "lint" or "hook"`, `"where": `, `"message": `, `"passes" and "fails": `,
		`{"kind": "check", "target": "N-0001", "title": "", "rule": "", "how": "test|lint|hook", "where": "path/from/the/root", "warns": false, "message": "", "passes": "", "fails": "", "proof": [{"note": "N-0001", "text": ""}], "reason": ""}`,
		"a rule of judgement", "a fact about an external system", "a procedure, something executed step by step", "could only fail after the push",
		"already enforces: that is \"retire\"", "In doubt, stay silent",
		// The pass wrote rules too narrow or too literal: it is told how not to.
		"the other forms of the same mistake", "the uses that look like it and are right", "not by one literal line",
		"Take the note's main prohibition", "propose a check that warns instead of refusing", "only when even a warning would be mostly wrong",
		"the legitimate cases closest to the mistake, not merely the recommended alternative", "one case per line",
		"what to do now with the exact command or function", "when it is right to go on",
		"may yield two proposals", `"warns": false`,
		"A case is always a single line", "reduced to the line that decides", "no code fences",
		"in a comment at the end of the case's own line",
		"why the check is worth having, then what it does not catch and its false alarms. Never empty",
	} {
		if !strings.Contains(parts[0], want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	// General: no example that hints at the notes of any real project.
	for _, no := range []string{"go test", "git checkout", "errors.Is", "error message matching", "terminal", "event stream"} {
		if strings.Contains(dreamCheckAnswer, no) {
			t.Errorf("the text of check hints at %q", no)
		}
	}
}

const (
	checkQuote = "Every command file starts with a package line."
	checkOther = "No command file may import the server package."
)

// checkFixture: N-0001 states two rules a machine could confirm, in a project
// that versions cmd/a.go and keeps cmd/untracked.go out of git.
func checkFixture(t *testing.T) (repo, proj, cache string, pass DreamNotesPass) {
	t.Helper()
	repo, proj, cache = notesProject(t, map[string]string{"cmd/a.go": "package cmd\n"})
	if err := os.WriteFile(filepath.Join(proj, "cmd", "untracked.go"), []byte("package cmd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedNotes(t, repo, proj,
		store.Note{ID: "N-0001", Title: "Commands", Reason: checkQuote + " " + checkOther, Components: []string{"cli"}},
		store.Note{ID: "N-0002", Title: "Bravo", Reason: "bravo body of the second note"})
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return repo, proj, cache, pass
}

// checkAnswer is one "check" of N-0001, with the keys of over in the place of
// the good ones.
func checkAnswer(t *testing.T, over map[string]any) string {
	t.Helper()
	m := map[string]any{"kind": "check", "target": "N-0001", "title": "Check the package line", "rule": "Every file under cmd/ opens with a package line.",
		"how": "test", "where": "cmd", "message": "Add the package line at the top of the file.", "passes": "package cmd", "fails": "func main() {}",
		"proof": []any{map[string]any{"note": "N-0001", "text": checkQuote}}, "reason": "A test can read the files."}
	maps.Copy(m, over)
	data, err := json.Marshal([]any{m})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// checkQueued is checkFixture with the good check queued as #1.
func checkQueued(t *testing.T) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache, pass := checkFixture(t)
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, checkAnswer(t, nil)), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	return repo, proj, cache
}

// F-0736 crit. 3: a check with every field is queued; one that lacks a field,
// or names a place that is not versioned, is dropped with its reason.
func TestFilterDreamNotes_Check(t *testing.T) {
	repo, proj, _, pass := checkFixture(t)
	if err := os.Symlink("cmd", filepath.Join(proj, "linked")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, proj, "add", "-f", "linked")
	quoted := func(note, text string) []any { return []any{map[string]any{"note": note, "text": text}} }
	for name, c := range map[string]struct {
		over map[string]any
		drop string
	}{
		"a folder":                  {nil, ""},
		"a folder with a slash":     {map[string]any{"where": "cmd/"}, ""},
		"a file":                    {map[string]any{"where": "cmd/a.go", "how": "lint"}, ""},
		"a hook":                    {map[string]any{"how": "hook"}, ""},
		"no rule":                   {map[string]any{"rule": " "}, DreamDropNoField},
		"no how":                    {map[string]any{"how": ""}, DreamDropNoField},
		"no where":                  {map[string]any{"where": ""}, DreamDropNoField},
		"no message":                {map[string]any{"message": ""}, DreamDropNoField},
		"no passing example":        {map[string]any{"passes": ""}, DreamDropNoField},
		"no failing example":        {map[string]any{"fails": "\n"}, DreamDropNoField},
		"another how":               {map[string]any{"how": "review"}, DreamDropHow},
		"an untracked file":         {map[string]any{"where": "cmd/untracked.go"}, DreamDropPlace},
		"a missing file":            {map[string]any{"where": "cmd/b.go"}, DreamDropPlace},
		"a missing folder":          {map[string]any{"where": "lint"}, DreamDropPlace},
		"the root":                  {map[string]any{"where": "."}, DreamDropPlace},
		"outside":                   {map[string]any{"where": "../cmd"}, DreamDropPlace},
		"a linked folder":           {map[string]any{"where": "linked"}, DreamDropPlace},
		"the same example twice":    {map[string]any{"fails": "package cmd "}, DreamDropSameExamples},
		"only comment lines":        {map[string]any{"passes": "// cmd/a.go\n# only\n"}, DreamDropNoField},
		"a flag is a case":          {map[string]any{"passes": "--flag value", "fails": "#include <x.h>"}, ""},
		"the same code, same note":  {map[string]any{"passes": "// a.go\npackage cmd", "fails": "// a.go\n package   cmd"}, DreamDropSameExamples},
		"the same code, a comment":  {map[string]any{"passes": "// a.go\npackage cmd", "fails": "// b.go\npackage cmd"}, ""},
		"a comment on one side":     {map[string]any{"passes": "// a.go\npackage cmd", "fails": "package cmd"}, ""},
		"no quote of the note":      {map[string]any{"proof": []any{}}, DreamDropNoProof},
		"a quote of another note":   {map[string]any{"proof": quoted("N-0002", "bravo body of the second note")}, DreamDropNoProof},
		"a quote that is not there": {map[string]any{"proof": quoted("N-0001", "Every file ends with a newline.")}, DreamDropQuote},
		"no reason":                 {map[string]any{"reason": ""}, DreamDropNoReason},
		"two notes":                 {map[string]any{"target": "N-0001,N-0002"}, DreamDropTarget},
	} {
		kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, c.over)))
		if err != nil {
			t.Fatal(err)
		}
		if c.drop != "" {
			if len(kept) != 0 || len(dropped[c.drop]) != 1 {
				t.Errorf("%s: kept %+v, dropped %v, want %s", name, kept, dropped, c.drop)
			}
			continue
		}
		if len(kept) != 1 || kept[0].Check == nil || kept[0].Target != "N-0001" || kept[0].Proof[0].Text != checkQuote {
			t.Errorf("%s: kept %+v, dropped %v", name, kept, dropped)
		}
	}
}

// F-0736 crit. 3: what the agent wrote goes to the shared backend redacted.
func TestFilterDreamNotes_CheckIsRedacted(t *testing.T) {
	repo, proj, _, pass := checkFixture(t)
	kept, _, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, map[string]any{"fails": "password = hunter2hunter2"})))
	if err != nil || len(kept) != 1 || strings.Contains(kept[0].Check.Fails, "hunter2") {
		t.Fatalf("%+v %v", kept, err)
	}
}

// F-0736 crit. 3: the same rule of the same text of the note does not come back
// once it waits, was accepted or rejected; another rule of that note does.
func TestFilterDreamNotes_CheckDoesNotComeBack(t *testing.T) {
	repo, proj, _, pass := checkFixture(t)
	first, _, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, nil)))
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	reworded := checkAnswer(t, map[string]any{"rule": "A command file has its package line.", "how": "lint", "where": "cmd/a.go"})
	other := checkAnswer(t, map[string]any{"rule": "cmd/ does not import the server.", "proof": []any{map[string]any{"note": "N-0001", "text": checkOther}}})
	for status, reason := range map[string]string{store.DreamOpen: DreamDropAlready, store.DreamAccepted: DreamDropAlready, store.DreamRejected: DreamDropRejected} {
		queue := []store.DreamProposal{first[0]}
		queue[0].Status = status
		kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, queue, rawNotes(t, reworded))
		if err != nil || len(kept) != 0 || len(dropped[reason]) != 1 {
			t.Errorf("%s: kept %+v, dropped %v %v", status, kept, dropped, err)
		}
		if kept, dropped, _, err = filterDreamNotes(newCardReads(repo), repo, proj, pass, queue, rawNotes(t, other)); err != nil || len(kept) != 1 {
			t.Errorf("%s, another rule: kept %+v, dropped %v %v", status, kept, dropped, err)
		}
	}
}

// F-0736 crit. 3: the request says which rule was already decided.
func TestBuildDreamNotes_SaysTheChecksDecided(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	for status, want := range map[string]string{
		store.DreamOpen:     `Already proposed: a check for the rule N-0001 states as "` + checkQuote + `", waiting for a person. Do not propose this check again.`,
		store.DreamAccepted: `Already accepted from this same text: a check for the rule`,
		store.DreamRejected: `Already rejected by a person, for this same text: a check for the rule`,
	} {
		queue, err := store.LoadDreamProposals(repo)
		if err != nil {
			t.Fatal(err)
		}
		queue[0].Status = status
		if err := store.SaveDreamProposals(repo, queue); err != nil {
			t.Fatal(err)
		}
		_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
		if err != nil || !strings.Contains(parts[0], want) {
			t.Errorf("%s: the request lacks %q (%v)", status, want, err)
		}
	}
}

// F-0736 crit. 5: accepting opens a candidate card of human origin with the
// check in its spec, linked to the note, which stays active; one commit.
func TestAcceptDream_CheckOpensACard(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	note, _ := dreamNoteText(repo, "N-0001")
	before := backendCommits(t, repo)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n := backendCommits(t, repo) - before; n != 1 {
		t.Errorf("%d commits, want the card, the link and the decision in one", n)
	}
	f, err := store.LoadFeature(repo, got.ID)
	if err != nil || f.State != domain.StateCandidate || f.Origin != "human" || f.Title != "Check the package line" || !slices.Equal(f.Components, []string{"cli"}) {
		t.Fatalf("%+v %v", f, err)
	}
	n, _ := store.LoadNote(repo, "N-0001")
	if after, _ := dreamNoteText(repo, "N-0001"); n.State != domain.NoteActive || !slices.Equal(n.Informs, []string{got.ID}) || after != note {
		t.Errorf("the note: %+v", n)
	}
	spec, err := os.ReadFile(FeatureDocPath(repo, got.ID, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	lang := store.DocsLanguage(repo)
	for _, issue := range doccheck.CheckBody(spec, doclang.Spec, lang, true) {
		t.Errorf("the spec: %s", issue.Detail)
	}
	for _, want := range []string{"[[N-0001]]", checkQuote, "Every file under cmd/ opens with a package line.", "Add the package line at the top of the file.", "package cmd", "func main() {}", "`cmd`", "cerne dream --notes",
		"`" + lint.EnforceMarkWord + " N-0001`", "cerne note check N-0001"} {
		if !strings.Contains(string(spec), want) {
			t.Errorf("the spec lacks %q:\n%s", want, spec)
		}
	}
	if _, ok := doccheck.SpecLevel(spec); !ok {
		t.Error("the spec has no level line")
	}
	ev := dreamEvent(t, repo, "dream.accepted")
	if ev == nil || ev.EntityID != got.ID || ev.Payload["kind"] != "check" || ev.Payload["target"] != "N-0001" || ev.Payload["chars_before"] != "" {
		t.Errorf("event %+v", ev)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamDecided) {
		t.Errorf("twice: %v", err)
	}
}

// F-0736 crit. 5: an accept that is refused writes nothing, leaves the proposal
// open and advises no flag.
func TestAcceptDream_CheckRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(t *testing.T, repo, proj string, p *store.DreamProposal)
		want  error
	}{
		"an older cerne dropped the check": {func(_ *testing.T, _, _ string, p *store.DreamProposal) { p.Check = nil }, ErrDreamStale},
		"an older cerne dropped the quote": {func(_ *testing.T, _, _ string, p *store.DreamProposal) { p.Proof = nil }, ErrDreamStale},
		"the place left": {func(t *testing.T, _, proj string, _ *store.DreamProposal) {
			gitIn(t, proj, "rm", "-q", "--cached", "cmd/a.go")
		}, ErrDreamStale},
		"a card of the same title lives": {func(t *testing.T, repo, proj string, _ *store.DreamProposal) {
			if _, err := CreateFeature(repo, proj, "Check the package line", "", "", nil, nil); err != nil {
				t.Fatal(err)
			}
		}, ErrDuplicateTitle},
		"the note changed": {func(t *testing.T, repo, proj string, _ *store.DreamProposal) {
			if _, err := addErrataLinked(repo, proj, "N-0001", "another rule", "human", nil, false, nil, nil); err != nil {
				t.Fatal(err)
			}
		}, ErrDreamStale},
	} {
		repo, proj, cache := checkQueued(t)
		queue, err := store.LoadDreamProposals(repo)
		if err != nil {
			t.Fatal(err)
		}
		c.spoil(t, repo, proj, &queue[0])
		if err := MutateAndSnapshot(repo, proj, func() (string, error) { return "cerne: spoil", store.SaveDreamProposals(repo, queue) }); err != nil && !errors.Is(err, gitback.ErrNothingToCommit) {
			t.Fatal(err)
		}
		before := backendCommits(t, repo)
		_, err = AcceptDream(repo, proj, cache, nil, "1", "", "", "")
		if !errors.Is(err, c.want) || strings.Contains(err.Error(), "--") {
			t.Errorf("%s: %v", name, err)
		}
		after, _ := store.LoadDreamProposals(repo)
		n, _ := store.LoadNote(repo, "N-0001")
		if after[0].Status != store.DreamOpen || len(n.Informs) != 0 || backendCommits(t, repo) != before {
			t.Errorf("%s: something was written: %+v %+v", name, after[0], n)
		}
	}
}

// moveCard moves the card to state, straight in the backend.
func moveCard(t *testing.T, repo, proj, id string, state domain.FeatureState) {
	t.Helper()
	f, err := store.LoadFeature(repo, id)
	if err != nil {
		t.Fatal(err)
	}
	f.State = state
	if err := MutateAndSnapshot(repo, proj, func() (string, error) { return "cerne: state", store.SaveFeature(repo, f) }); err != nil && !errors.Is(err, gitback.ErrNothingToCommit) {
		t.Fatal(err)
	}
}

// F-0736 crit. 3, 6: while the card of a note is not done, the note is not
// retired as in-code and no other check of it is queued; a rejected or
// superseded card frees it, and a done one is told to the next pass.
func TestDreamCheck_TheCardHoldsTheNote(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	card := got.ID
	const retire = `[{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"cmd/a.go","text":"package cmd\n// every file has one"}],"reason":"r"}]`
	if err := os.WriteFile(filepath.Join(proj, "cmd", "a.go"), []byte("package cmd\n// every file has one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := checkAnswer(t, map[string]any{"rule": "cmd/ does not import the server.", "proof": []any{map[string]any{"note": "N-0001", "text": checkOther}}})
	const exists = "The check exists: "
	const open = "A card for a check of this note is open: "
	for _, c := range []struct {
		state domain.FeatureState
		holds bool
		line  string
	}{
		{domain.StateCandidate, true, open},
		{domain.StateImplemented, true, open},
		{domain.StateRejected, false, ""},
		{domain.StateSuperseded, false, ""},
		{domain.StateDone, false, exists},
	} {
		moveCard(t, repo, proj, card, c.state)
		pass, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{open, exists} {
			if strings.Contains(parts[0], line+card) != (line == c.line) {
				t.Errorf("%s: the request says %q: %t", c.state, line, line != c.line)
			}
		}
		for reason, answer := range map[string]string{DreamDropCheckWaits: retire, DreamDropCardOpen: other} {
			kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, answer))
			if err != nil {
				t.Fatal(err)
			}
			if c.holds {
				if len(kept) != 0 || !slices.Equal(dropped[reason], []string{"N-0001 (" + card + ")"}) {
					t.Errorf("%s: kept %+v, dropped %v, want %s", c.state, kept, dropped, reason)
				}
			} else if len(kept) != 1 {
				t.Errorf("%s: %s held still: %v", c.state, answer, dropped)
			}
		}
	}
}

// F-0736 crit. 6: what was queued before the card waits for it, refused inside
// the lock, and is free once the card is done.
func TestAcceptDream_WaitsForTheCard(t *testing.T) {
	repo, proj, cache, pass := checkFixture(t)
	if err := os.WriteFile(filepath.Join(proj, "cmd", "a.go"), []byte("package cmd\n// every file has one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := checkAnswer(t, map[string]any{"title": "Check the server import", "rule": "cmd/ does not import the server.", "proof": []any{map[string]any{"note": "N-0001", "text": checkOther}}})
	answer := `[` + strings.Trim(checkAnswer(t, nil), "[]") + `,` + strings.Trim(other, "[]") +
		`,{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"cmd/a.go","text":"package cmd\n// every file has one"}],"reason":"r"}]`
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, answer), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	card, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"2", "3"} {
		before := backendCommits(t, repo)
		_, err := AcceptDream(repo, proj, cache, nil, ref, "", "", "")
		if !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), card.ID) || strings.Contains(err.Error(), "--") {
			t.Errorf("%s: %v", ref, err)
		}
		if n, _ := store.LoadNote(repo, "N-0001"); n.State != domain.NoteActive || backendCommits(t, repo) != before {
			t.Errorf("%s: something was written", ref)
		}
	}
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 2 || views[0].StaleWhy != DreamStaleCheck || views[0].StaleNote != card.ID {
		t.Fatalf("%+v %v", views, err)
	}
	moveCard(t, repo, proj, card.ID, domain.StateDone)
	if _, err := AcceptDream(repo, proj, cache, nil, "3", "", "", ""); err != nil {
		t.Errorf("the retirement after done: %v", err)
	}
	if ev := dreamEvent(t, repo, "dream.accepted"); ev.Payload["why"] != "in-code" {
		t.Errorf("the retirement does not say why: %+v", ev.Payload)
	}
}

func featuresOff(t *testing.T, proj string) {
	t.Helper()
	rc := filepath.Join(proj, ".cernerc")
	if _, err := os.Stat(rc); err != nil {
		if err := os.WriteFile(rc, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := project.SetSetting(proj, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
}

// F-0736 crit. 5: with the feature flow off no card is opened, asked for or
// queued.
func TestDreamCheck_FeatureFlowOff(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	featuresOff(t, proj)
	before := backendCommits(t, repo)
	_, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	queue, _ := store.LoadDreamProposals(repo)
	all, _ := store.LoadAllFeatures(repo)
	if !errors.Is(err, ErrFeaturesDisabled) || queue[0].Status != store.DreamOpen || len(all) != 0 || backendCommits(t, repo) != before {
		t.Fatalf("accept: %v, %s, %d card(s)", err, queue[0].Status, len(all))
	}
	pass, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{"- check: ", `"kind": "check"`, "the rules a check could confirm"} {
		if strings.Contains(parts[0], no) {
			t.Errorf("the request still says %q", no)
		}
	}
	kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, nil)))
	if err != nil || len(kept) != 0 || len(dropped[DreamDropNoFlow]) != 1 {
		t.Errorf("kept %+v, dropped %v %v", kept, dropped, err)
	}
}

// F-0736 crit. 6: what holds a note holds the ones that take its place, by a
// shortening, a merge or a runbook that keeps a part of it, queued before the
// card or proposed after.
func TestDreamCheck_TheHoldFollowsTheSuccessor(t *testing.T) {
	for name, replace := range map[string]func(t *testing.T, repo, proj, id string) string{
		"shortened": func(t *testing.T, repo, proj, id string) string {
			_, succ, err := SupersedeNoteWithContent(repo, proj, id, "Commands, short", checkQuote+" "+checkOther, "", "shorter")
			if err != nil {
				t.Fatal(err)
			}
			return succ.ID
		},
		"merged": func(t *testing.T, repo, proj, id string) string {
			_, succ, err := supersedeNotes(repo, proj, []string{"N-0002", id}, "Both", checkQuote+" "+checkOther, "", "one", true, false, nil, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			return succ.ID
		},
		"split into a runbook": func(t *testing.T, repo, proj, id string) string {
			var succ store.Note
			if err := mutateAndSnapshot(repo, proj, true, func() (string, error) {
				var err error
				_, succ, _, err = writeSuccessor(repo, []string{id}, "", checkQuote+" "+checkOther, "", "split", false, false, true, nil, DocAuthor{}, false)
				return "cerne: split", err
			}); err != nil {
				t.Fatal(err)
			}
			return succ.ID
		},
	} {
		repo, proj, cache := checkQueued(t)
		got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proj, "cmd", "a.go"), []byte("package cmd\n// every file has one\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		id := replace(t, repo, proj, "N-0001")
		if name != "merged" { // a chain of two; N-0002 left in the merge already
			id = replace(t, repo, proj, id)
		}
		holds(t, repo, proj, cache, name, id, got.ID)
	}
}

// holds checks that note id is held by card, and told it exists once done.
func holds(t *testing.T, repo, proj, cache, name, id, card string) {
	t.Helper()
	pass, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parts[0], "A card for a check of this note is open: "+card) {
		t.Errorf("%s: the request does not say the card is open", name)
	}
	answer := `[` + strings.Trim(checkAnswer(t, map[string]any{"target": id, "proof": []any{map[string]any{"note": id, "text": checkOther}}}), "[]") +
		`,{"kind":"retire","target":"` + id + `","why":"in-code","proof":[{"file":"cmd/a.go","text":"package cmd\n// every file has one"}],"reason":"r"}]`
	kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, answer))
	held := []string{id + " (" + card + ")"}
	if err != nil || len(kept) != 0 || !slices.Equal(dropped[DreamDropCardOpen], held) || !slices.Equal(dropped[DreamDropCheckWaits], held) {
		t.Errorf("%s: kept %+v, dropped %v %v", name, kept, dropped, err)
	}
	moveCard(t, repo, proj, card, domain.StateDone)
	if _, parts, err = BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now()); err != nil || !strings.Contains(parts[0], "The check exists: "+card) {
		t.Errorf("%s: the request does not say the check exists (%v)", name, err)
	}
}

// F-0736 crit. 6: a card or a log that cannot be read holds the note, and the
// accept refuses.
func TestDreamCheck_AnUnreadCardHolds(t *testing.T) {
	for name, spoil := range map[string]func(repo, card string) (string, string){
		"the card": func(repo, card string) (string, string) {
			return filepath.Join(repo, "entities", "features", card+".json"), "{torn"
		},
		"the event log": func(repo, _ string) (string, string) {
			return filepath.Join(repo, "events", "zz-torn.ndjson"), "{torn\n"
		},
	} {
		repo, proj, cache, pass := checkFixture(t)
		other := checkAnswer(t, map[string]any{"title": "Check the server import", "rule": "cmd/ does not import the server.", "proof": []any{map[string]any{"note": "N-0001", "text": checkOther}}})
		if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[`+strings.Trim(checkAnswer(t, nil), "[]")+`,`+strings.Trim(other, "[]")+`]`), DreamRun{}, time.Now()); err != nil {
			t.Fatal(err)
		}
		got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		path, garbage := spoil(repo, got.ID)
		if name == "the card" {
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(path, []byte(garbage), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "torn"}, {"push", "-q", "origin", "HEAD"}} {
			gitIn(t, repo, args...)
		}
		before := backendCommits(t, repo)
		_, err = AcceptDream(repo, proj, cache, nil, "2", "", "", "")
		if !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), "could not be read") || backendCommits(t, repo) != before {
			t.Errorf("%s: accept: %v", name, err)
		}
		kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, other))
		if err != nil || len(kept) != 0 || len(dropped[DreamDropCardOpen]) != 1 {
			t.Errorf("%s: kept %+v, dropped %v %v", name, kept, dropped, err)
		}
	}
}

// F-0736 crit. 5: a title like the one of a live card or work refuses without
// telling the person to give the rule up: the other item may close.
func TestAcceptDream_CheckTitleTakenWaits(t *testing.T) {
	for name, take := range map[string]func(repo, proj string) (string, error){
		"the same title": func(repo, proj string) (string, error) {
			f, err := CreateFeature(repo, proj, "Check the package line", "", "", nil, nil)
			return f.ID, err
		},
		"a similar title": func(repo, proj string) (string, error) {
			f, err := CreateFeature(repo, proj, "Check the package line now", "", "", nil, nil)
			return f.ID, err
		},
		"an active work": func(repo, proj string) (string, error) {
			w, err := StartWork(repo, proj, "Check the package line now", nil, "agent", true, nil, "")
			return w.Work.ID, err
		},
	} {
		repo, proj, cache := checkQueued(t)
		id, err := take(repo, proj)
		if err != nil {
			t.Fatal(err)
		}
		before := backendCommits(t, repo)
		_, err = AcceptDream(repo, proj, cache, nil, "1", "", "", "")
		want := []string{id, "accept it again once " + id + " closes", "if " + id + " already covers the rule, reject it with 'cerne dream reject 1'"}
		for _, w := range want {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("%s: lacks %q: %v", name, w, err)
			}
		}
		if !errors.Is(err, ErrSimilarExists) && !errors.Is(err, ErrDuplicateTitle) || backendCommits(t, repo) != before {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// F-0736 crit. 1, 4: an example keeps its indentation; only the blank lines
// around it go.
func TestFilterDreamNotes_CheckKeepsIndentation(t *testing.T) {
	repo, proj, _, pass := checkFixture(t)
	kept, _, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, map[string]any{"passes": "\r\n\n    indented first\r\n\tsecond\n\n", "fails": "  \n  other"})))
	if err != nil || len(kept) != 1 || kept[0].Check.Passes != "    indented first\n\tsecond" || kept[0].Check.Fails != "  other" {
		t.Fatalf("%+v %v", kept, err)
	}
}

// F-0736 crit. 4, 5: a check that warns, with several cases, is kept and its
// card says so, one case apart from the other and cited by the criteria.
func TestAcceptDream_CheckThatWarnsWithCases(t *testing.T) {
	repo, proj, cache, pass := checkFixture(t)
	answer := checkAnswer(t, map[string]any{"warns": true, "passes": "keep one\n\nkeep two", "fails": "bad one\nbad two", "reason": "It misses the third spelling."})
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, answer), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 1 || !got.Queued[0].Check.Warns {
		t.Fatalf("%+v %v", got, err)
	}
	accepted, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile(FeatureDocPath(repo, accepted.ID, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"avisa, sem recusar, em cada caso que falha (F1, F2)", "cada caso que passa (P1, P2)", "Avisa e deixa seguir", "It misses the third spelling.",
		"**P1**\n```\nkeep one\n```", "**P2**\n```\nkeep two\n```", "**F1**\n```\nbad one\n```", "**F2**\n```\nbad two\n```",
	} {
		if !strings.Contains(string(spec), want) {
			t.Errorf("the spec lacks %q:\n%s", want, spec)
		}
	}
	if strings.Contains(string(spec), "A verificação recusa") {
		t.Errorf("a check that warns refuses:\n%s", spec)
	}
}

// F-0736: a comment line heads the cases below it in the card; it has no
// number and the criteria count the cases only.
func TestAcceptDream_CheckCommentLinesHeadTheCases(t *testing.T) {
	repo, proj, cache, pass := checkFixture(t)
	answer := checkAnswer(t, map[string]any{"passes": "// a.go\nkeep one\nkeep two\n# b.go\nkeep three", "fails": "// a.go\nbad one"})
	if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, answer), DreamRun{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	accepted, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile(FeatureDocPath(repo, accepted.ID, "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"(F1)", "(P1, P2, P3)", "```\n// a.go\n```\n\n**P1**\n```\nkeep one\n```", "**P2**\n```\nkeep two\n```",
		"```\n# b.go\n```\n\n**P3**\n```\nkeep three\n```", "```\n// a.go\n```\n\n**F1**\n```\nbad one\n```",
	} {
		if !strings.Contains(string(spec), want) {
			t.Errorf("the spec lacks %q:\n%s", want, spec)
		}
	}
	if strings.Contains(string(spec), "**P4**") || strings.Contains(string(spec), "**F2**") {
		t.Errorf("a comment line is numbered:\n%s", spec)
	}
}

// F-0736 crit. 2, 6: two rules of one note in one answer are both queued; the
// second waits for the card of the first and is accepted after it.
func TestDreamCheck_TwoRulesOfOneNote(t *testing.T) {
	repo, proj, cache, pass := checkFixture(t)
	other := checkAnswer(t, map[string]any{"title": "Forbid the server import", "rule": "cmd/ does not import the server.", "proof": []any{map[string]any{"note": "N-0001", "text": checkOther}}})
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, `[`+strings.Trim(checkAnswer(t, nil), "[]")+`,`+strings.Trim(other, "[]")+`]`), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	first, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = AcceptDream(repo, proj, cache, nil, "2", "", "", "")
	queue, _ := store.LoadDreamProposals(repo)
	if !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), "accept it after "+first.ID) || queue[1].Status != store.DreamOpen {
		t.Fatalf("while the first is open: %v, %s", err, queue[1].Status)
	}
	moveCard(t, repo, proj, first.ID, domain.StateDone)
	if _, err := AcceptDream(repo, proj, cache, nil, "2", "", "", ""); err != nil {
		t.Errorf("after it: %v", err)
	}
}

// F-0736 crit. 3, 4: a code fence an example came wrapped in is no case, and an
// example of fences alone is a missing field.
func TestFilterDreamNotes_CheckDropsFences(t *testing.T) {
	repo, proj, _, pass := checkFixture(t)
	kept, _, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, map[string]any{"passes": "```sh\nkeep one\n```\n\n  ~~~~\nkeep two\n  ~~~~", "fails": "```` c++\nbad\n````"})))
	if err != nil || len(kept) != 1 || kept[0].Check.Passes != "keep one\n\nkeep two" || kept[0].Check.Fails != "bad" {
		t.Fatalf("%+v %v", kept, err)
	}
	_, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, map[string]any{"fails": "```go\n\n```"})))
	if err != nil || len(dropped[DreamDropNoField]) != 1 {
		t.Errorf("dropped %v %v", dropped, err)
	}
}

// F-0736 crit. 3: a case on both sides is one example, whatever the blank lines
// and the spaces around it; the accept asks the same.
func TestDreamCheck_ACaseOnBothSides(t *testing.T) {
	repo, proj, cache, pass := checkFixture(t)
	_, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, nil, rawNotes(t, checkAnswer(t, map[string]any{"passes": "keep\n\n  shared  ", "fails": "shared\nbad"})))
	if err != nil || len(dropped[DreamDropSameExamples]) != 1 {
		t.Fatalf("dropped %v %v", dropped, err)
	}
	if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, checkAnswer(t, nil)), DreamRun{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	queue, err := store.LoadDreamProposals(repo)
	if err != nil {
		t.Fatal(err)
	}
	queue[0].Check.Passes = queue[0].Check.Fails + "\nanother"
	if err := store.SaveDreamProposals(repo, queue); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "edited"}, {"push", "-q", "origin", "HEAD"}} {
		gitIn(t, repo, args...)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), DreamDropSameExamples) {
		t.Errorf("accept: %v", err)
	}
}

// F-0736: the comment above a case is part of what the case says, and the
// accept asks the same.
func TestDreamCheck_AcceptReadsTheCommentLines(t *testing.T) {
	repo, proj, cache, pass := checkFixture(t)
	if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, checkAnswer(t, map[string]any{"passes": "// a.go\nvar ask = canAsk", "fails": "// a.go\nask := mode != 0"})), DreamRun{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	queue, err := store.LoadDreamProposals(repo)
	if err != nil || len(queue) != 1 {
		t.Fatalf("%v %v", queue, err)
	}
	queue[0].Check.Fails = "// a.go\nvar ask = canAsk"
	if err := store.SaveDreamProposals(repo, queue); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "edited"}, {"push", "-q", "origin", "HEAD"}} {
		gitIn(t, repo, args...)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), DreamDropSameExamples) {
		t.Errorf("accept: %v", err)
	}
}

// F-0736 crit. 6: a card that no longer exists holds nothing; one that cannot
// be read still holds (TestDreamCheck_AnUnreadCardHolds).
func TestDreamCheck_AGoneCardHoldsNothing(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, "entities", "features", got.ID+".json")); err != nil {
		t.Fatal(err)
	}
	cards, err := dreamCheckCards(repo)
	if err != nil || cards["N-0001"].open != "" || cards["N-0001"].err != nil {
		t.Errorf("%+v %v", cards["N-0001"], err)
	}
}

// F-0736 crit. 5: a check queued before the feature flow was turned off waits,
// and says why; the flow back on, it is accepted.
func TestDreamCheck_QueuedBeforeTheFlowWasOff(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	featuresOff(t, proj)
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 || views[0].StaleWhy != DreamStaleNoFlow || views[0].StaleNote != "N-0001" {
		t.Fatalf("%+v %v", views, err)
	}
	if got := DreamStaleText("N-0001", DreamStaleNoFlow); !strings.Contains(got, "the feature flow is off") {
		t.Error(got)
	}
}

// F-0736 crit. 3, 6: the rule of a delivered check is not queued again for the
// note that took the place of its note.
func TestDreamCheck_TheSuccessorDoesNotAskAgain(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	moveCard(t, repo, proj, got.ID, domain.StateDone)
	_, succ, err := SupersedeNoteWithContent(repo, proj, "N-0001", "Commands, short", checkQuote+" "+checkOther, "", "shorter")
	if err != nil {
		t.Fatal(err)
	}
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	queue, err := store.LoadDreamProposals(repo)
	if err != nil {
		t.Fatal(err)
	}
	cite := func(text string) []any { return []any{map[string]any{"note": succ.ID, "text": text}} }
	answer := func(text string) []RawDreamNote {
		return rawNotes(t, checkAnswer(t, map[string]any{"target": succ.ID, "proof": cite(text)}))
	}
	kept, dropped, _, err := filterDreamNotes(newCardReads(repo), repo, proj, pass, queue, answer(checkQuote))
	if err != nil || len(kept) != 0 || len(dropped[DreamDropAlready]) != 1 {
		t.Errorf("the same rule: kept %+v, dropped %v %v", kept, dropped, err)
	}
	if kept, dropped, _, err = filterDreamNotes(newCardReads(repo), repo, proj, pass, queue, answer(checkOther)); err != nil || len(kept) != 1 {
		t.Errorf("another rule: kept %+v, dropped %v %v", kept, dropped, err)
	}
}

// declareModules makes modules the ones of the project, and gives N-0001 a card
// of each of from to inform.
func declareModules(t *testing.T, repo, proj string, modules []string, from ...string) {
	t.Helper()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		p, err := store.LoadProject(repo)
		if err != nil {
			return "", err
		}
		p.Modules = modules
		return "cerne: modules", store.SaveProject(repo, p)
	}); err != nil {
		t.Fatal(err)
	}
	for i, m := range from {
		f, err := CreateFeature(repo, proj, fmt.Sprintf("Origin %d", i), m, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := LinkNote(repo, proj, "N-0001", []string{f.ID}, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// B-0169: when neither the note nor the place names a module, the cards the
// note informs do; without a single one, the person says it and no proposal is
// called stale for that.
func TestAcceptDream_CheckModule(t *testing.T) {
	modules := []string{"one", "commons"}
	for name, c := range map[string]struct {
		from    []string
		choices []string
		say     string
		want    string
	}{
		"the card of the note":        {[]string{"commons"}, nil, "", "commons"},
		"two cards of one module":     {[]string{"one", "one"}, nil, "", "one"},
		"the cards disagree":          {[]string{"one", "commons"}, modules, "", ""},
		"no card":                     {nil, modules, "", ""},
		"the person says it":          {nil, modules, "one", "one"},
		"the person knows better":     {[]string{"commons"}, nil, "one", "one"},
		"a module nobody declared":    {nil, modules, "nope", ""},
		"a declared one, cards apart": {[]string{"one", "commons"}, modules, "commons", "commons"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, proj, cache := checkQueued(t)
			declareModules(t, repo, proj, modules, c.from...)
			q, err := DreamQueueOf(repo, proj, cache, nil)
			if err != nil || len(q.Proposals) != 1 || !slices.Equal(q.Proposals[0].Modules, c.choices) || q.Proposals[0].Stale() {
				t.Fatalf("the queue: %+v %v, want the choices %v", q.Proposals, err, c.choices)
			}
			before := backendCommits(t, repo)
			got, err := AcceptDream(repo, proj, cache, nil, "1", "", c.say, "")
			if c.want == "" {
				if err == nil || errors.Is(err, ErrDreamStale) || !strings.Contains(err.Error(), "one, commons") || strings.Contains(err.Error(), "dream reject") {
					t.Errorf("%v", err)
				}
				if c.say == "" && !strings.Contains(err.Error(), "cerne dream accept 1 --module <module>") {
					t.Errorf("the refusal does not say how: %v", err)
				}
				if open, _ := DreamPending(repo, cache); len(open) != 1 || backendCommits(t, repo) != before {
					t.Error("something was written")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if f, err := store.LoadFeature(repo, got.ID); err != nil || f.Module != c.want {
				t.Errorf("module %q %v, want %q", f.Module, err, c.want)
			}
		})
	}
}

// B-0169: only a check opens a card, so only a check takes a module.
func TestAcceptDream_ModuleIsOfACheck(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	queue, _ := store.LoadDreamProposals(repo)
	queue[0].Kind = "retire"
	if err := MutateAndSnapshot(repo, proj, func() (string, error) { return "cerne: kind", store.SaveDreamProposals(repo, queue) }); err != nil {
		t.Fatal(err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "one", ""); err == nil || !strings.Contains(err.Error(), "--module") {
		t.Errorf("%v", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "C-0001"); err == nil || !strings.Contains(err.Error(), "--capability") { // B-0170
		t.Errorf("%v", err)
	}
	if n, _ := store.LoadNote(repo, "N-0001"); n.State != domain.NoteActive {
		t.Error("the note left")
	}
}

// taxonomy gives the project the capabilities titles name, C-0001 on, and links
// the note to one card per entry of from, each with those capabilities.
func taxonomy(t *testing.T, repo, proj string, titles []string, from ...[]string) {
	t.Helper()
	for _, title := range titles {
		if _, err := CreateCapability(repo, proj, title, ""); err != nil {
			t.Fatal(err)
		}
	}
	for i, caps := range from {
		f, err := CreateFeature(repo, proj, fmt.Sprintf("Origin %d", i), "", "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(caps) > 0 {
			if _, err := LinkFeatureCapabilities(repo, proj, f.ID, caps, false); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := LinkNote(repo, proj, "N-0001", []string{f.ID}, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// B-0170: the card an accept opens passes the check of the approve as it is
// born, in each language, refusing or warning, in a project with a taxonomy.
func TestAcceptDream_CheckCardIsApprovable(t *testing.T) {
	for _, l := range doclang.Langs() {
		for _, warns := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s warns=%v", l, warns), func(t *testing.T) {
				repo, proj, cache := checkQueued(t)
				taxonomy(t, repo, proj, []string{"Command line", "Screens"}, []string{"C-0002"})
				queue, err := store.LoadDreamProposals(repo)
				if err != nil {
					t.Fatal(err)
				}
				queue[0].Check.Warns = warns
				if err := MutateAndSnapshot(repo, proj, func() (string, error) {
					p, err := store.LoadProject(repo)
					if err != nil {
						return "", err
					}
					p.DocsLanguage = string(l)
					return "cerne: language", errors.Join(store.SaveProject(repo, p), store.SaveDreamProposals(repo, queue))
				}); err != nil {
					t.Fatal(err)
				}
				got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
				if err != nil {
					t.Fatal(err)
				}
				if imps, err := ApproveReadiness(repo, proj, got.ID); err != nil || len(imps) != 0 {
					t.Errorf("the card cannot be approved as it is: %+v %v", imps, err)
				}
			})
		}
	}
}

// B-0170: the card takes the capabilities the cards of the note share; without
// one, the queue offers the tree and the refusal says how to answer.
func TestAcceptDream_CheckCapability(t *testing.T) {
	for name, c := range map[string]struct {
		titles []string
		from   [][]string
		retire string
		say    string
		want   []string // nil: refused, unless no title
		asked  bool
	}{
		"no taxonomy":                {},
		"the only one":               {titles: []string{"A"}, want: []string{"C-0001"}},
		"the card of the note":       {titles: []string{"A", "B"}, from: [][]string{{"C-0002"}}, want: []string{"C-0002"}},
		"what two cards share":       {titles: []string{"A", "B"}, from: [][]string{{"C-0001", "C-0002"}, {"C-0002"}}, want: []string{"C-0002"}},
		"a card with none is silent": {titles: []string{"A", "B"}, from: [][]string{nil, {"C-0001"}}, want: []string{"C-0001"}},
		"the cards disagree":         {titles: []string{"A", "B"}, from: [][]string{{"C-0001"}, {"C-0002"}}, asked: true},
		"the cards disagree, three":  {titles: []string{"A", "B"}, from: [][]string{{"C-0001"}, {"C-0002"}, {"C-0001"}}, asked: true},
		"no card":                    {titles: []string{"A", "B"}, asked: true},
		"a retired one is no choice": {titles: []string{"A", "B"}, retire: "C-0001", want: []string{"C-0002"}},
		"the person says it":         {titles: []string{"A", "B"}, say: "c-0002", want: []string{"C-0002"}, asked: true},
		"the person knows better":    {titles: []string{"A", "B"}, from: [][]string{{"C-0001"}}, say: "C-0002", want: []string{"C-0002"}},
		"one nobody declared":        {titles: []string{"A", "B"}, say: "C-0009", asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			repo, proj, cache := checkQueued(t)
			taxonomy(t, repo, proj, c.titles, c.from...)
			if c.retire != "" {
				if _, err := RetireCapability(repo, proj, c.retire, "gone"); err != nil {
					t.Fatal(err)
				}
			}
			q, err := DreamQueueOf(repo, proj, cache, nil)
			if err != nil || len(q.Proposals) != 1 || (len(q.Proposals[0].Capabilities) > 0) != c.asked || q.Proposals[0].Stale() {
				t.Fatalf("the queue: %+v %v, asked %v", q.Proposals, err, c.asked)
			}
			before := backendCommits(t, repo)
			got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", c.say)
			if c.want == nil && len(c.titles) > 0 {
				if err == nil || errors.Is(err, ErrDreamStale) {
					t.Errorf("%v", err)
				}
				if c.say == "" && !strings.Contains(err.Error(), "cerne dream accept 1 --capability C-…") {
					t.Errorf("the refusal does not say how: %v", err)
				}
				if open, _ := DreamPending(repo, cache); len(open) != 1 || backendCommits(t, repo) != before {
					t.Error("something was written")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if f, err := store.LoadFeature(repo, got.ID); err != nil || !slices.Equal(f.Capabilities, c.want) {
				t.Errorf("capabilities %v %v, want %v", f.Capabilities, err, c.want)
			}
		})
	}
}

// B-0170: the picker tells two nodes of one title apart, and one refusal asks
// for the module and the capability together.
func TestAcceptDream_CheckAsksBoth(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	taxonomy(t, repo, proj, []string{"Studio", "Alpha"})
	for _, parent := range []string{"C-0001", "C-0002"} {
		if _, err := CreateCapability(repo, proj, "Issues", parent); err != nil {
			t.Fatal(err)
		}
	}
	declareModules(t, repo, proj, []string{"one", "commons"})
	q, err := DreamQueueOf(repo, proj, cache, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []DreamCapability{{"C-0002", "Alpha"}, {"C-0004", "Alpha › Issues"}, {"C-0001", "Studio"}, {"C-0003", "Studio › Issues"}}
	if !slices.Equal(q.Proposals[0].Capabilities, want) {
		t.Errorf("%+v", q.Proposals[0].Capabilities)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err == nil || !strings.Contains(err.Error(), "cerne dream accept 1 --module <module> --capability C-…") {
		t.Errorf("%v", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "one", "C-0003"); err != nil {
		t.Error(err)
	}
}

// B-0170: a note without a tag still opens a card the approve takes.
func TestAcceptDream_CheckOfAnUntaggedNote(t *testing.T) {
	repo, proj, cache := checkQueued(t)
	n, err := store.LoadNote(repo, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	n.Facets, n.Components = nil, nil
	if err := MutateAndSnapshot(repo, proj, func() (string, error) { return "cerne: untag", store.SaveNote(repo, n) }); err != nil {
		t.Fatal(err)
	}
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if imps, err := ApproveReadiness(repo, proj, got.ID); err != nil || len(imps) != 0 {
		t.Errorf("%+v %v", imps, err)
	}
}

// B-0171: the card an accepted check opened says so, with the work of the pass
// that proposed it when the pass recorded one; any other card says nothing.
func TestDreamOriginOf(t *testing.T) {
	for name, tc := range map[string]struct {
		run  DreamRun
		want DreamOrigin
	}{
		"the pass had a work":     {DreamRun{Work: "W-0007"}, DreamOrigin{Work: "W-0007", WorkTitle: "Dreaming over the notes"}},
		"the work is gone":        {DreamRun{Work: "W-0099"}, DreamOrigin{Work: "W-0099"}},
		"the pass was on a card":  {DreamRun{Work: "F-0042"}, DreamOrigin{}},
		"the pass recorded no id": {DreamRun{}, DreamOrigin{}},
	} {
		t.Run(name, func(t *testing.T) {
			repo, proj, cache, pass := checkFixture(t)
			if err := MutateAndSnapshot(repo, proj, func() (string, error) {
				return "seed", store.SaveWork(repo, store.Work{ID: "W-0007", Title: "Dreaming over the notes", State: domain.WorkActive})
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, checkAnswer(t, nil)), tc.run, time.Now()); err != nil {
				t.Fatal(err)
			}
			card, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			got, err := DreamOriginOf(repo, card.ID)
			if err != nil || got == nil || *got != tc.want {
				t.Errorf("got %+v %v, want %+v", got, err, tc.want)
			}
			if other, err := DreamOriginOf(repo, "F-0999"); err != nil || other != nil {
				t.Errorf("a card of no proposal: %+v %v", other, err)
			}
		})
	}
}
