package app

import (
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const eachCondition = "The release train or a hotfix, as N-0001 says."

// eachSide is side with its own text for the answer "each in its case".
func eachSide(id, quote, other, own string) map[string]any {
	s := side(id, quote, other)
	s["own"] = map[string]any{"text": own, "gist": "Deploy day by case.", "removed": []string{"the absolute rule"}}
	return s
}

func eachRaw(t *testing.T, condition string, sides ...map[string]any) string {
	t.Helper()
	var list []map[string]any
	if err := json.Unmarshal([]byte(conflictRaw(t, sides...)), &list); err != nil {
		t.Fatal(err)
	}
	list[0]["condition"] = condition
	data, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// F-0740 crit. 3: a wrong shape in the two new keys costs only the field, not
// the whole answer.
func TestFilterDreamNotes_ConflictEachInItsCaseWrongShape(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	n1 := eachSide("N-0001", conflictN1, "Say Tuesdays there.", "Trains go out on Tuesdays.")
	n2 := eachSide("N-0002", conflictN2, "Say any day there.", "A hotfix goes out any day.")
	good := eachRaw(t, eachCondition, n1, n2)
	with := func(own any) map[string]any {
		s := eachSide("N-0002", conflictN2, "Say any day there.", "x")
		s["own"] = own
		return s
	}
	bad := map[string]string{
		"own is a string":        eachRaw(t, eachCondition, n1, with("")),
		"own is a list":          eachRaw(t, eachCondition, n1, with([]string{"a"})),
		"removed is a string":    eachRaw(t, eachCondition, n1, with(map[string]any{"text": "A hotfix.", "gist": "g", "removed": "x"})),
		"condition is a list":    strings.Replace(good, `"condition":`, `"condition":["a"],"was":`, 1),
		"condition is an object": strings.Replace(good, `"condition":`, `"condition":{"a":1},"was":`, 1),
	}
	for name, raw := range bad {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, raw)
		if len(kept) != 1 || kept[0].When != "" || kept[0].Sides[0].Own != nil || kept[0].Sides[1].Own != nil {
			t.Errorf("%s: kept %+v, dropped %v", name, kept, dropped)
		}
	}
}

// F-0740 crit. 2, 3, 4: the field is optional and all or nothing, and what goes
// into a note passes the rules of the text that replaces a losing one.
func TestFilterDreamNotes_ConflictEachInItsCase(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	n1 := eachSide("N-0001", conflictN1, "Say Tuesdays there.", "Trains go out on Tuesdays.")
	n2 := eachSide("N-0002", conflictN2, "Say any day there.", "A hotfix goes out any day.")
	dec := eachSide("D-0001", conflictD, "Say Mondays there.", "Mondays are frozen for trains.")

	kept, dropped := triggerFilter(t, repo, proj, pass, nil, eachRaw(t, eachCondition, n1, n2))
	if len(kept) != 1 {
		t.Fatalf("%v", dropped)
	}
	p := kept[0]
	if p.When != eachCondition || p.Sides[0].Own == nil || p.Sides[1].Own == nil || p.Sides[0].Own.Text != "Trains go out on Tuesdays." ||
		p.Sides[1].Own.Gist != "Deploy day by case." || len(p.Sides[1].Own.Removed) != 1 || p.Sides[0].Other != "Say Tuesdays there." {
		t.Errorf("kept %+v", p)
	}
	kept, _ = triggerFilter(t, repo, proj, pass, nil, eachRaw(t, eachCondition, n1, dec))
	if len(kept) != 1 || kept[0].When == "" || kept[0].Sides[1].Own == nil || kept[0].Sides[1].Own.Text != "Mondays are frozen for trains." {
		t.Errorf("note and decision: %+v", kept)
	}

	own := func(s map[string]any, k string, v any) map[string]any {
		out, inner := map[string]any{}, map[string]any{}
		for key, val := range s {
			out[key] = val
		}
		for key, val := range s["own"].(map[string]any) {
			inner[key] = val
		}
		inner[k] = v
		out["own"] = inner
		return out
	}
	without := side("N-0002", conflictN2, "Say any day there.")
	for _, c := range []struct {
		name, condition string
		sides           []map[string]any
	}{
		{"no field at all", "", []map[string]any{side("N-0001", conflictN1, "Say Tuesdays there."), without}},
		{"no condition", " ", []map[string]any{n1, n2}},
		{"one side without its text", eachCondition, []map[string]any{n1, without}},
		{"empty text", eachCondition, []map[string]any{n1, own(n2, "text", " ")}},
		{"no gist", eachCondition, []map[string]any{n1, own(n2, "gist", "")}},
		{"no removed list", eachCondition, []map[string]any{own(n1, "removed", nil), n2}},
		{"secret condition", "password = hunter2hunter2", []map[string]any{n1, n2}},
		{"secret text", eachCondition, []map[string]any{n1, own(n2, "text", "password = hunter2hunter2")}},
		{"secret gist", eachCondition, []map[string]any{own(n1, "gist", "token = hunter2hunter2"), n2}},
		{"secret line of a decision", eachCondition, []map[string]any{n1, own(dec, "text", "password = hunter2hunter2")}},
		// copies of what is there, or of each other, are not each in its case
		{"own text is the current one", eachCondition, []map[string]any{n1, own(n2, "text", "Deploy on any day of  the week,\nFriday included.")}},
		{"the two texts are the same", eachCondition, []map[string]any{n1, own(n2, "text", "Trains go out  on Tuesdays.")}},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, eachRaw(t, c.condition, c.sides...))
		if len(kept) != 1 {
			t.Errorf("%s: the contradiction was dropped: %v", c.name, dropped)
			continue
		}
		p := kept[0]
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if p.When != "" || p.Sides[0].Own != nil || p.Sides[1].Own != nil || p.Sides[0].Other == "" || p.Sides[1].Other == "" ||
			strings.Contains(string(data), "hunter2") || strings.Contains(string(data), `"own"`) {
			t.Errorf("%s: %s", c.name, data)
		}
	}
}

// eachQueued is conflictFixture with one contradiction between a and b in the
// queue as #1, carrying the field: each side's own text is "<id> in its case."
// unless own says otherwise. The two notes have their own tags.
func eachQueued(t *testing.T, a, b string, own map[string]string) (repo, proj, cache string) {
	t.Helper()
	repo, proj, cache, pass := conflictFixture(t)
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		for id, comp := range map[string]string{"N-0001": "cli", "N-0002": "ui"} {
			n, err := store.LoadNote(repo, id)
			if err != nil {
				return "", err
			}
			n.Components, n.When, n.Informs = []string{comp}, []string{"edit:a.go"}, []string{"D-0001"}
			if err := store.SaveNote(repo, n); err != nil {
				return "", err
			}
		}
		return "cerne: tags", nil
	}); err != nil {
		t.Fatal(err)
	}
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now(), conflictInstr(t, proj)...)
	if err != nil {
		t.Fatal(err)
	}
	quotes := map[string]string{"N-0001": conflictN1, "N-0002": conflictN2, "D-0001": conflictD, "CLAUDE.md": conflictClaud}
	var sides []map[string]any
	for _, id := range []string{a, b} {
		text := own[id]
		if text == "" {
			text = id + " in its case."
		}
		sides = append(sides, eachSide(id, quotes[id], "New words from "+id+".", text))
	}
	got, err := IngestDreamNotes(repo, proj, pass, []int{1}, rawNotes(t, eachRaw(t, eachCondition, sides...)), DreamRun{}, time.Now())
	if err != nil || len(got.Queued) != 1 || got.Queued[0].When == "" {
		t.Fatalf("%+v %v", got, err)
	}
	return repo, proj, cache
}

func commitsSince(t *testing.T, repo, sha string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "rev-list", "--count", sha+"..HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// F-0740 crit. 6, 10: both notes change in one commit, with the decision; each
// new one keeps the tags of the one it replaces.
func TestAcceptDream_ConflictEachInItsCaseRewritesBothNotes(t *testing.T) {
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", nil)
	since := time.Now().Add(-time.Hour)
	head := headOf(t, repo)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n := commitsSince(t, repo, head); n != "1" {
		t.Errorf("%s commits, want 1", n)
	}
	if got.Keep != "both" || got.Lost != "" || got.Edit != "" || got.ID == "" || got.Also == "" || got.Proposal.Status != store.DreamAccepted {
		t.Fatalf("%+v", got)
	}
	for id, old := range map[string]string{got.ID: "N-0001", got.Also: "N-0002"} {
		n, err := store.LoadNote(repo, id)
		if err != nil {
			t.Fatal(err)
		}
		was, _ := store.LoadNote(repo, old)
		if was.State != domain.NoteSuperseded || was.SupersededBy != id || n.State != domain.NoteActive || n.Gist != "Deploy day by case." ||
			!slices.Equal(n.Components, was.Components) || !slices.Equal(n.When, was.When) || !slices.Equal(n.Informs, was.Informs) || len(n.Components) == 0 {
			t.Errorf("%s from %s: %+v, was %+v", id, old, n, was)
		}
		if body, _ := dreamNoteText(repo, id); body != id+" in its case." {
			t.Errorf("%s says %q", id, body)
		}
	}
	ev := dreamEvent(t, repo, "dream.accepted")
	if ev == nil || ev.EntityID != got.ID || ev.Payload["keep"] != "both" || ev.Payload["created"] != got.ID+","+got.Also || ev.Payload["kind"] != "conflict" ||
		ev.Payload["notes_out"] != "2" || ev.Payload["notes_in"] != "2" || ev.Payload["chars_before"] != strconv.Itoa(len(conflictN1+conflictN2)) {
		t.Errorf("event %+v", ev)
	}
	decided, err := DreamDecidedViews(repo, cache)
	if err != nil || len(decided) != 1 || decided[0].Kept != "both" || decided[0].Result != got.ID || decided[0].ResultAlso != got.Also {
		t.Errorf("history %+v, %v", decided, err)
	}
	events, err := store.ReadEvents(repo)
	if err != nil {
		t.Fatal(err)
	}
	// what a card says of either new note counts for the dreaming
	for i, id := range []string{got.ID, got.Also} {
		events = append(events, domain.NewEvent("F-000"+strconv.Itoa(i+1), eventNoteFeedback, map[string]string{"helped": id}, "human"))
	}
	r := DreamResultOf(events, since, time.Now().Add(time.Hour))
	if r == nil || r.ConflictsResolved != 1 || r.ConflictsRejected != 0 || r.Helped != 2 || r.CharsAfter != len("N-0001 in its case.N-0002 in its case.") {
		t.Errorf("results %+v", r)
	}
}

// F-0740 crit. 6: the second note fails after the first was written: both stay
// as they were, the proposal stays open and nothing is committed.
func TestAcceptDream_ConflictEachInItsCaseIsAllOrNothing(t *testing.T) {
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", map[string]string{"N-0002": "# Hotfix deploy window\n\nBody."})
	dreamNote(t, repo, proj, "Hotfix deploy window")
	head, bodies, notes := headOf(t, repo), activeNoteBodies(t, repo), noteStates(t, repo)
	var similar *SimilarExistsError // the second note's write is what refused
	_, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if !errors.As(err, &similar) {
		t.Fatalf("err = %v", err)
	}
	// F-0740 crit. 6: rejecting would bury a real contradiction, so the refusal
	// names the note in the way and the answers still open
	for _, w := range []string{"nothing was changed", similar.Live[0].ID, "'cerne dream accept 1 --keep N-0001'", "'cerne dream accept 1 --keep N-0002'"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q lacks %q", err, w)
		}
	}
	if strings.Contains(err.Error(), "reject") {
		t.Errorf("advises to reject: %q", err)
	}
	if headOf(t, repo) != head || !slices.Equal(activeNoteBodies(t, repo), bodies) || !slices.Equal(noteStates(t, repo), notes) {
		t.Errorf("something changed: %v", noteStates(t, repo))
	}
	if out, err := exec.Command("git", "-C", repo, "status", "--porcelain").Output(); err != nil || len(out) != 0 {
		t.Errorf("tree left dirty: %s %v", out, err)
	}
	if open, err := DreamPending(repo, cache); err != nil || len(open) != 1 {
		t.Errorf("proposal: %+v %v", open, err)
	}
}

func noteStates(t *testing.T, repo string) []string {
	t.Helper()
	all, err := store.LoadAllNotes(repo)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range all {
		out = append(out, n.ID+" "+string(n.State))
	}
	return out
}

// F-0740 crit. 6: two new texts under the same heading are not a repeated note.
func TestAcceptDream_ConflictEachInItsCaseTwoTextsOfOneSubject(t *testing.T) {
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", map[string]string{"N-0001": "# Deploy day by case\n\nTrains.", "N-0002": "# Deploy day by case\n\nHotfixes."})
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", ""); err != nil {
		t.Fatal(err)
	}
}

// F-0740 crit. 7: a decision or a file is not changed; the person is told what
// to write there, and the note is swapped.
func TestAcceptDream_ConflictEachInItsCaseWithADecisionOrAFile(t *testing.T) {
	for other, want := range map[string][]string{
		"D-0001":    {"D-0001 gives way to a new decision, which you record", "Until you do, the old text still contradicts the new note", "First record the new decision with 'cerne decision new'", "\n  cerne decision supersede D-0001 --by ", "--reason \"each in its case\"", "D-0001 in its case."},
		"CLAUDE.md": {"CLAUDE.md says this with your edit", "Until you do, the old text still contradicts the new note", "line 3", conflictClaud, "CLAUDE.md in its case."},
	} {
		repo, proj, cache := eachQueued(t, other, "N-0001", nil)
		file, decision := readFile(t, proj, "CLAUDE.md"), readFile(t, repo, "content/decisions/D-0001.md")
		head := headOf(t, repo)
		got, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
		if err != nil {
			t.Fatalf("%s: %v", other, err)
		}
		for _, w := range append(want, "The edit is yours") {
			if !strings.Contains(got.Edit, w) {
				t.Errorf("%s: %q lacks %q", other, got.Edit, w)
			}
		}
		if body, _ := dreamNoteText(repo, got.ID); body != got.ID+" in its case." || got.Also != "" || commitsSince(t, repo, head) != "1" {
			t.Errorf("%s: %+v says %q", other, got, body)
		}
		if readFile(t, proj, "CLAUDE.md") != file || readFile(t, repo, "content/decisions/D-0001.md") != decision {
			t.Errorf("%s: it was changed", other)
		}
	}
}

// F-0740 crit. 8: without the field "both" is refused and the answers that
// exist are named; with it, a refusal names the fourth one too.
func TestAcceptDream_ConflictEachInItsCaseNeedsTheField(t *testing.T) {
	const answer = "'cerne dream accept 1 --keep both'"
	repo, proj, cache := conflictQueued(t, "N-0001", "N-0002")
	head := headOf(t, repo)
	_, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if !errors.Is(err, ErrDreamKeep) || strings.Contains(err.Error(), answer) || headOf(t, repo) != head {
		t.Fatalf("err = %v", err)
	}
	for _, w := range []string{"--keep N-0001'", "--keep N-0002'", "no contradiction", `--reason "both hold"`} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q lacks %q", err, w)
		}
	}
	repo, proj, cache = eachQueued(t, "N-0001", "N-0002", nil)
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, ErrDreamKeep) || !strings.Contains(err.Error(), answer) {
		t.Errorf("err = %v", err)
	}
}

// F-0740 crit. 6: what changed since the pass is not rewritten.
func TestAcceptDream_ConflictEachInItsCaseGoneStale(t *testing.T) {
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", nil)
	if _, err := addErrataLinked(repo, proj, "N-0002", "More.", "human", nil, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	head := headOf(t, repo)
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", ""); !errors.Is(err, ErrDreamStale) || headOf(t, repo) != head {
		t.Fatalf("err = %v", err)
	}
}

// F-0740 crit. 6, 7: a new text that cites a replaced note, the other side's or
// its own, cites the note that took its place.
func TestAcceptDream_ConflictEachInItsCaseCitesTheNewNotes(t *testing.T) {
	const cites = "Unlike N-0002 and [[N-0002]], not N-00021; was N-0001."
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", map[string]string{"N-0001": cites, "N-0002": "A hotfix, see [[N-0001]]."})
	rewriteQueue(t, repo, proj, func(p *store.DreamProposal) { p.Sides[1].Own.Gist = "Hotfix, not N-0001." })
	got, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if err != nil {
		t.Fatal(err)
	}
	a, b := got.ID, got.Also
	for id, want := range map[string]string{a: "Unlike " + b + " and [[" + b + "]], not N-00021; was " + a + ".", b: "A hotfix, see [[" + a + "]]."} {
		if body, _ := dreamNoteText(repo, id); body != want {
			t.Errorf("%s says %q, want %q", id, body, want)
		}
	}
	if n, _ := store.LoadNote(repo, b); n.Gist != "Hotfix, not "+a+"." {
		t.Errorf("gist %q", n.Gist)
	}

	repo, proj, cache = eachQueued(t, "N-0001", "CLAUDE.md", map[string]string{"CLAUDE.md": "Any day for a hotfix, as N-0001 says."})
	got, err = AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Edit, "as "+got.ID+" says.") {
		t.Errorf("edit = %q", got.Edit)
	}
}

// F-0740 crit. 3, 8: an empty own text in the queue is no fourth answer.
func TestAcceptDream_ConflictEachInItsCaseEmptyTextIsNoAnswer(t *testing.T) {
	repo, proj, cache := eachQueued(t, "N-0001", "N-0002", nil)
	rewriteQueue(t, repo, proj, func(p *store.DreamProposal) { p.Sides[1].Own.Text = "" })
	head := headOf(t, repo)
	_, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
	if !errors.Is(err, ErrDreamKeep) || headOf(t, repo) != head {
		t.Fatalf("err = %v", err)
	}
}

// F-0740 crit. 3: the body of a note without its erratum is a copy too.
func TestFilterDreamNotes_ConflictEachInItsCaseBodyWithoutErrata(t *testing.T) {
	repo, proj, cache, _ := conflictFixture(t)
	if _, err := addErrataLinked(repo, proj, "N-0002", "An erratum on the days.", "human", nil, false, nil, nil); err != nil {
		t.Fatal(err)
	}
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now(), conflictInstr(t, proj)...)
	if err != nil {
		t.Fatal(err)
	}
	raw := eachRaw(t, eachCondition, eachSide("N-0001", conflictN1, "x", "Trains on Tuesdays."), eachSide("N-0002", conflictN2, "y", conflictN2))
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, raw)
	if len(kept) != 1 || kept[0].When != "" || kept[0].Sides[1].Own != nil {
		t.Errorf("kept %+v, dropped %v", kept, dropped)
	}
}

// F-0740 crit. 7: a whole new decision comes with the commands that record it;
// a fragment is shown as before.
func TestDreamDecisionRecord(t *testing.T) {
	const supersede = `cerne decision supersede D-0001 --by D-NNNN --reason "each in its case"`
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"whole":            {"# Freeze by case\n\n## Context\n\nTwo cases.\n\n## Decisão\n\nBoth.", []string{`cerne decision new "Freeze by case" --file <file>`, supersede}},
		"like the old one": {"# Title of D-0001\n\n## Decision\n\nBoth.", []string{`cerne decision new "Title of D-0001" --file <file> --force`, supersede}},
		// a shell would run or cut these: the heading of the file is the title
		"shell characters":    {"# Freeze `main` by \"case\"\n\n## Decision\n\nBoth.", []string{`cerne decision new --file <file>`, supersede}},
		"a title like a flag": {"# -race stays on\n\n## Decision\n\nBoth.", []string{`cerne decision new --file <file>`, supersede}},
		"no title":            {"Mondays are frozen for trains.", nil},
		"title alone":         {"# Freeze by case", nil},
		"no section":          {"# Freeze by case\n\nMondays for trains.", nil},
		// without a Decision section the new decision would decide nothing
		"context alone":          {"# Freeze by case\n\n## Context\n\nTwo cases.", nil},
		"an empty section":       {"# Freeze by case\n\n## Decision\n", nil},
		"the section in a fence": {"# Freeze by case\n\n## Context\n\n```\n## Decision\n```", nil},
	} {
		repo, _, _, _ := conflictFixture(t)
		if got := dreamDecisionRecord(repo, "D-0001", c.text, asIs); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// F-0740 crit. 7: --force only passes over the decision being replaced; with
// another one like the new title, the guard is left to say so.
func TestDreamDecisionRecord_ForceOnlyForTheOldOne(t *testing.T) {
	for name, c := range map[string]struct {
		other, title string
		force        bool
	}{
		"only the old one": {"Unrelated subject", "Title of D-0001", true},
		"a third one too":  {"Title of D-0001", "Title of D-0001", false},
		"only a third one": {"Freeze by case", "Freeze by case", false},
		"none is like it":  {"Unrelated subject", "Hotfix windows", false},
	} {
		repo, proj, _, _ := conflictFixture(t)
		conflictDecision(t, repo, proj, "D-0002", "active", "## Decision\n\nAnother one.\n", time.Now())
		setDecision(t, repo, proj, "D-0002", func(d *store.Decision) { d.Title = c.other })
		got := dreamDecisionRecord(repo, "D-0001", "# "+c.title+"\n\n## Decision\n\nBoth.", asIs)
		if len(got) != 2 || strings.HasSuffix(got[0], " --force") != c.force {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func setDecision(t *testing.T, repo, proj, id string, f func(*store.Decision)) {
	t.Helper()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		d, err := store.LoadDecision(repo, id)
		if err != nil {
			return "", err
		}
		f(&d)
		return "cerne: decision", store.SaveDecision(repo, d)
	}); err != nil {
		t.Fatal(err)
	}
}

// F-0740 crit. 5, 7: the commands come with the accept, not before it: run
// first, they would make the proposal stale.
func TestAcceptDream_ConflictEachInItsCaseWholeDecision(t *testing.T) {
	const whole = "# Freeze by case\n\n## Context\n\nSee N-0001.\n\n## Decision\n\nMondays for trains."
	const supersede = `cerne decision supersede D-0001 --by D-NNNN --reason "each in its case"`
	const compare = "Compare with 'cerne show D-0001' before recording"
	for _, c := range []struct {
		name, text string
		commands   int
		says       []string
	}{
		{"whole", whole, 2, []string{compare, "\n  cerne decision new \"Freeze by case\" --file <file>\n  " + supersede + "\n"}},
		{"fragment", "Mondays are frozen for trains.", 1, []string{compare, "First record the new decision with 'cerne decision new'", "\n  " + supersede + "\n"}},
	} {
		repo, proj, cache := eachQueued(t, "D-0001", "N-0001", map[string]string{"D-0001": c.text})
		got, err := AcceptDream(repo, proj, cache, nil, "1", "both", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Record) != c.commands || got.Record[len(got.Record)-1] != supersede {
			t.Errorf("%s: record %q", c.name, got.Record)
		}
		for _, w := range append(c.says, strings.ReplaceAll(c.text, "N-0001", got.ID)) {
			if !strings.Contains(got.Edit, w) {
				t.Errorf("%s: %q lacks %q", c.name, got.Edit, w)
			}
		}
	}
}

// F-0740 crit. 3, 4: text cerne hid from the request would be written back into
// a decision or a file.
func TestFilterDreamNotes_ConflictEachInItsCaseRedactedSide(t *testing.T) {
	repo, proj, _, pass := conflictFixture(t)
	n1 := eachSide("N-0001", conflictN1, "Say Tuesdays there.", "Trains go out on Tuesdays.")
	for _, other := range []map[string]any{
		eachSide("D-0001", conflictD, "Say Mondays there.", "The token is "+redacted+" on Mondays."),
		eachSide("CLAUDE.md", conflictClaud, "Say green there.", "The token is "+redacted+" when green."),
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, eachRaw(t, eachCondition, n1, other))
		if len(kept) != 1 || kept[0].When != "" || kept[0].Sides[1].Own != nil {
			t.Errorf("%s: kept %+v, dropped %v", other["id"], kept, dropped)
		}
	}
}

func asIs(id string) string { return id }

// F-0740 crit. 7: the new decision keeps the tags and the links of the old one,
// or it would leave the context of the tasks that one served.
func TestDreamDecisionRecord_KeepsTagsAndLinks(t *testing.T) {
	repo, proj, _, _ := conflictFixture(t)
	setDecision(t, repo, proj, "D-0001", func(d *store.Decision) {
		d.Facets, d.Components, d.Informs = []string{"infra", "process"}, []string{"deploy"}, []string{"N-0001", "F-9999"}
	})
	got := dreamDecisionRecord(repo, "D-0001", "# Hotfix windows\n\n## Decision\n\nBoth.", func(id string) string {
		return strings.Replace(id, "N-0001", "N-0002", 1) // a replaced note
	})
	// F-9999 is gone: naming it would make the command refuse
	if want := `cerne decision new "Hotfix windows" --file <file> --facet infra,process --component deploy --informs N-0002`; len(got) != 2 || got[0] != want {
		t.Errorf("%q, want %q", got, want)
	}
}
