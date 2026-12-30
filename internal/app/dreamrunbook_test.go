package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// runbookBody is a runbook body in the docs language of repo, with steps S1..Sn.
func runbookBody(repo string, steps int) string {
	var b strings.Builder
	for i, h := range doclang.Sections(doclang.Runbook, store.DocsLanguage(repo)) {
		b.WriteString("## " + h + "\n\n")
		if i != 2 {
			b.WriteString("Text of the section.\n\n")
			continue
		}
		for n := 1; n <= steps; n++ {
			b.WriteString("S" + string(rune('0'+n)) + ". `make step` prints ok.\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func runbookRaw(t *testing.T, fields map[string]any) string {
	t.Helper()
	m := map[string]any{"kind": "runbook", "reason": "r"}
	for k, v := range fields {
		m[k] = v
	}
	raw, err := json.Marshal([]any{m})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func seedRunbook(t *testing.T, repo, proj, title string) store.Runbook {
	t.Helper()
	rb, err := CreateRunbook(repo, proj, title, runbookBody(repo, 3), nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	return rb
}

// F-0734 crit. 1, 4, 7
func TestFilterDreamNotes_Runbook(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	seedRunbook(t, repo, proj, "Deploy the API")
	body := runbookBody(repo, 3)
	ok := map[string]any{"target": "N-0001", "title": "Retry a call", "text": body, "removed": []string{}}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for key, val := range ok {
			m[key] = val
		}
		m[k] = v
		return m
	}
	for _, c := range []struct {
		name, drop string
		fields     map[string]any
	}{
		{"whole note", "", ok},
		{"mixed", "", map[string]any{"target": "N-0001", "title": "Retry a call", "text": body, "removed": []string{}, "keeps": "Retry backs off.", "gist": "Back off."}},
		{"no title", DreamDropText, with("title", " ")},
		{"no body", DreamDropText, with("text", "")},
		{"format", DreamDropFormat, with("text", "S1. a\nS2. b\nS3. c\n")},
		{"its own frontmatter", DreamDropFormat, with("text", "---\ncerne_id: RB-0009\n---\n\n"+body)},
		{"its own title", DreamDropFormat, with("text", "\n# Retry a call\n\n"+body)},
		{"two steps", DreamDropFewSteps, with("text", runbookBody(repo, 2))},
		{"secret", DreamDropSecret, with("text", body+"password = hunter2hunter2\n")},
		{"title taken", DreamDropTitleTaken, with("title", "deploy the api")},
		{"no removed list", DreamDropRemoved, with("removed", nil)},
		{"mixed without a gist", DreamDropGist, with("keeps", "Retry backs off.")},
		{"two targets", DreamDropTarget, with("target", "N-0001,N-0002")},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, runbookRaw(t, c.fields))
		if c.drop != "" {
			if len(kept) != 0 || len(dropped[c.drop]) != 1 {
				t.Errorf("%s: kept %d, dropped %v, want %s", c.name, len(kept), dropped, c.drop)
			}
			continue
		}
		if len(kept) != 1 {
			t.Errorf("%s: dropped %v", c.name, dropped)
			continue
		}
		p := kept[0]
		why := dreamWhyProcedure
		if c.name == "mixed" {
			why = dreamWhyMixed
		}
		if p.Kind != "runbook" || p.Target != "N-0001" || p.Why != why || p.Title != "Retry a call" || p.NoteHashes["N-0001"] == "" || (p.Keeps != "") != (why == dreamWhyMixed) {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
}

// F-0734 crit. 3: the erratum keeps the note it came from, and once proposed it
// does not come back for the same note, whatever the agent words it and whatever
// a person decided.
func TestFilterDreamNotes_ErrataOfAnActiveRunbook(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	raw := func(note, text string) string {
		return `[{"kind":"errata","target":"` + rb.ID + `","note":"` + note + `","text":"` + text + `","reason":"r"}]`
	}
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, raw("N-0001", "S2 takes a flag now."))
	if len(kept) != 1 || kept[0].Target != rb.ID || dreamSourceNote(kept[0]) != "N-0001" || kept[0].NoteHashes["N-0001"] != pass.Hashes["N-0001"] {
		t.Fatalf("kept %+v, dropped %v", kept, dropped)
	}
	for status, reason := range map[string]string{store.DreamOpen: DreamDropAlready, store.DreamAccepted: DreamDropAlready, store.DreamRejected: DreamDropRejected} {
		was := kept[0]
		was.Status = status
		if again, d := triggerFilter(t, repo, proj, pass, []store.DreamProposal{was}, raw("N-0001", "Other words.")); len(again) != 0 || len(d[reason]) != 1 {
			t.Errorf("%s again = %+v, %v", status, again, d)
		}
		lines := dreamNotesDecided(repo, proj, []store.DreamProposal{was}, pass.Hashes)["N-0001"]
		if len(lines) != 1 {
			t.Errorf("%s: not listed under the note: %v", status, lines)
			continue
		}
		block := renderDreamNote(store.Note{ID: "N-0001"}, "x", dreamNoteData{decided: map[string][]store.DreamProposal{"N-0001": lines}})
		if !strings.Contains(block, "errata "+rb.ID) || !strings.Contains(block, "Do not propose it again") || (status == store.DreamAccepted) != strings.Contains(block, "Already accepted") {
			t.Errorf("%s: block %q", status, block)
		}
	}
	for name, bad := range map[string]string{
		"no runbook":       strings.Replace(raw("N-0001", "x"), rb.ID, "RB-0099", 1),
		"a note's":         strings.Replace(raw("N-0001", "x"), rb.ID, "N-0001", 1),
		"no source note":   raw("", "x"),
		"a retired source": raw("N-0005", "x"),
	} {
		if k, d := triggerFilter(t, repo, proj, pass, nil, bad); len(k) != 0 || len(d) != 1 {
			t.Errorf("%s: %+v, %v", name, k, d)
		}
	}
	_, parts, err := BuildDreamNotes(repo, proj, t.TempDir(), "", notesFile, time.Now())
	if err != nil || !strings.Contains(parts[0], `"note": "N-0001"`) {
		t.Errorf("the request does not ask for the source note: %v", err)
	}
}

// F-0734 crit. 3
func TestDreamViews_TheErratumOfARunbookSaysItsNote(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	cache := t.TempDir()
	kept, _ := triggerFilter(t, repo, proj, pass, nil, `[{"kind":"errata","target":"`+rb.ID+`","note":"N-0001","text":"More.","reason":"r"}]`)
	dreamQueued(t, repo, proj, cache, kept...)
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 || views[0].SourceNote != "N-0001" || views[0].Stale() {
		t.Fatalf("%+v, %v", views, err)
	}
}

// F-0734 crit. 2, 3, 4
func TestFilterDreamProposals_Runbook(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	body := runbookBody(repo, 3)
	raw := func(mod func(*RawDreamProposal)) RawDreamProposal {
		return dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Title, r.Text = "runbook", "Run the tests", body
			if mod != nil {
				mod(r)
			}
		})
	}
	kept, dropped, err := FilterDreamProposals(repo, dreamPassOf(), nil, []RawDreamProposal{
		raw(nil),
		raw(func(r *RawDreamProposal) { r.Excerpts = r.Excerpts[:2] }),
		raw(func(r *RawDreamProposal) { r.Text = runbookBody(repo, 2) }),
		raw(func(r *RawDreamProposal) { r.Text += "password = hunter2hunter2\n" }),
		raw(func(r *RawDreamProposal) { r.Title = "DEPLOY the API" }),
		raw(func(r *RawDreamProposal) { r.Scope = "personal" }),
		raw(func(r *RawDreamProposal) { r.Kind, r.Target, r.Text = "errata", rb.ID, "S2 takes a flag now." }),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].Kind != "runbook" || kept[0].Target != "" || kept[0].Count != 3 || kept[1].Target != rb.ID {
		t.Fatalf("kept %+v", kept)
	}
	want := map[string]int{DreamDropFewSessions: 1, DreamDropFewSteps: 1, DreamDropSecret: 1, DreamDropTitleTaken: 1, DreamDropScope: 1}
	for k, n := range want {
		if dropped[k] != n {
			t.Errorf("dropped %v, want %v", dropped, want)
			break
		}
	}
}

// F-0734 crit. 1, 3, 7
func TestBuildDreamNotes_OffersTheRunbookKind(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"})
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	old := seedRunbook(t, repo, proj, "Old procedure")
	if _, err := TransitionRunbook(repo, proj, old.ID, "", "gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := RetagRunbook(repo, proj, rb.ID, nil, []string{"cli"}, false, true, true); err != nil {
		t.Fatal(err)
	}
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	headings := doclang.Sections(doclang.Runbook, store.DocsLanguage(repo))
	for _, w := range append([]string{`"kind": "runbook"`, `"removed"`, `"keeps"`, `"S1.", "S2."`, rb.ID + "  Deploy the API  [cli]", `"kind": "errata", "target": "RB-0001"`}, append(runbookWritingAsks, headings...)...) {
		if !strings.Contains(parts[0], w) {
			t.Errorf("the request lacks %q", w)
		}
	}
	if strings.Contains(parts[0], "Old procedure") {
		t.Error("a retired runbook is listed")
	}
}

// F-0734 crit. 2, 3
func TestBuildDreamPrompt_OffersTheRunbookKind(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	pass := dreamPassOf()
	pass.Runbooks = DreamRunbookLines(repo)
	got := BuildDreamPrompt(doclang.EN, pass, nil, nil, "", "answer.json")
	for _, w := range append([]string{"- runbook:", `"S1.", "S2."`, "## Procedure", "3 sessions", rb.ID + "  Deploy the API", `"kind": "errata", "target": "RB-0001"`, "|runbook"}, runbookWritingAsks...) {
		if !strings.Contains(got, w) {
			t.Errorf("the prompt lacks %q", w)
		}
	}
}

// runbookQueued is a project with a tagged, linked and triggered note and a
// "runbook" proposal of it in the queue, as an ingestion queues it.
func runbookQueued(t *testing.T, keeps string) (repo, proj, cache string, note store.Note) {
	t.Helper()
	repo, proj, cache = notesProject(t, map[string]string{"a.go": "package a\n"})
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Release by hand", Reason: "Tag, push, check.", Informs: []string{"D-0001"}, Facets: []string{"infra"}, Components: []string{"cli"}, When: []string{"bash:git tag"}, Questions: []string{"how do I ship?"}})
	seedRunbook(t, repo, proj, "Something else entirely")
	pass, _, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]any{"target": "N-0001", "title": "Cut a release", "text": runbookBody(repo, 3), "removed": []string{}}
	if keeps != "" {
		fields["keeps"], fields["gist"] = keeps, "Releases are cut by hand."
	}
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, runbookRaw(t, fields))
	if len(kept) != 1 {
		t.Fatalf("dropped %v", dropped)
	}
	note, err = store.LoadNote(repo, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	dreamQueued(t, repo, proj, cache, kept[0])
	return repo, proj, cache, note
}

func headOf(t *testing.T, repo string) string {
	t.Helper()
	sha, err := gitback.HeadSHA(repo)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// F-0734 crit. 5
func TestAcceptDream_ARunbookTakesTheNoteOutInOneCommit(t *testing.T) {
	repo, proj, cache, note := runbookQueued(t, "")
	before := headOf(t, repo)
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	rb, err := store.LoadRunbook(repo, got.ID)
	if err != nil || rb.State != domain.RunbookActive || rb.Title != "Cut a release" || !slices.Equal(rb.Components, note.Components) || !slices.Equal(rb.Facets, note.Facets) {
		t.Fatalf("runbook %+v, %v", rb, err)
	}
	if !slices.Equal(rb.Questions, note.Questions) { // F-0750 crit. 1: the note leaves its questions to it
		t.Errorf("questions = %q", rb.Questions)
	}
	body, _ := store.LoadRunbookContent(repo, rb.ID)
	for _, w := range []string{"S3.", "[[N-0001]]", "[[D-0001]]", "lint:ok-superseded N-0001"} {
		if !strings.Contains(body, w) {
			t.Errorf("the runbook lacks %q:\n%s", w, body)
		}
	}
	n, _ := store.LoadNote(repo, "N-0001")
	if n.State != domain.NoteSuperseded || n.SupersededBy != rb.ID || got.Note != "" {
		t.Errorf("note %+v, got %+v", n, got)
	}
	// two commits: the accept and the closing of the proposal
	out, err := exec.Command("git", "-C", repo, "rev-list", "--count", before+"..HEAD").Output()
	if err != nil || strings.TrimSpace(string(out)) != "2" {
		t.Errorf("commits = %s, %v", out, err)
	}
	e := dreamEvent(t, repo, "dream.accepted")
	if e == nil || e.EntityID != rb.ID || e.Payload["kind"] != "runbook" || e.Payload["notes_out"] != "1" || e.Payload["notes_in"] != "0" || e.Payload["chars_after"] != "0" || e.Payload["chars_before"] == "0" {
		t.Errorf("event %+v", e)
	}
}

// F-0734 crit. 7
func TestAcceptDream_AMixedNoteShortensAndPointsAtTheRunbook(t *testing.T) {
	repo, proj, cache, note := runbookQueued(t, "A release is cut by hand, never by CI: the owner's call.")
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	old, _ := store.LoadNote(repo, "N-0001")
	succ, err := store.LoadNote(repo, got.Note)
	if err != nil || old.State != domain.NoteSuperseded || old.SupersededBy != succ.ID || succ.Title != note.Title || succ.Gist != "Releases are cut by hand." || !slices.Equal(succ.When, note.When) || !slices.Equal(succ.Informs, note.Informs) {
		t.Fatalf("old %+v, succ %+v, %v", old, succ, err)
	}
	text, _ := dreamNoteText(repo, succ.ID)
	if !strings.HasPrefix(text, "A release is cut by hand") || !strings.HasSuffix(text, "[["+got.ID+"]]") {
		t.Errorf("successor = %q", text)
	}
	e := dreamEvent(t, repo, "dream.accepted")
	if e == nil || e.Payload["note"] != succ.ID || e.Payload["notes_in"] != "1" || e.Payload["chars_after"] != strconv.Itoa(utf8.RuneCountInString(text)) {
		t.Errorf("event %+v", e)
	}
}

// F-0734 crit. 4, 5: what the accept refuses, it refuses with nothing written.
func TestAcceptDream_ARunbookRefusedChangesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		keeps  string
		breaks func(t *testing.T, repo, proj string)
		want   error
	}{
		"the note changed": {"", func(t *testing.T, repo, proj string) {
			if _, err := AddErrata(repo, proj, "N-0001", "One more step.", "human"); err != nil {
				t.Fatal(err)
			}
		}, ErrDreamStale},
		"the title was taken": {"", func(t *testing.T, repo, proj string) { seedRunbook(t, repo, proj, "cut a release") }, ErrDreamStale},
		"an older cerne lost what stays": {"Kept.", func(t *testing.T, repo, proj string) {
			rewriteQueue(t, repo, proj, func(p *store.DreamProposal) { p.Keeps = "" })
		}, ErrDreamStale},
		// fails after the runbook is written: the new heading of what stays is
		// another note's title
		"the successor is refused": {"# Payments go through the queue\n\nKept.", func(t *testing.T, repo, proj string) {
			if _, err := CreateNote(repo, proj, "Payments go through the queue", "another", nil, nil, nil, nil, "", nil, false, true); err != nil {
				t.Fatal(err)
			}
		}, ErrSimilarExists},
	} {
		repo, proj, cache, _ := runbookQueued(t, c.keeps)
		c.breaks(t, repo, proj)
		head := headOf(t, repo)
		if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		n, _ := store.LoadNote(repo, "N-0001")
		all, _ := store.LoadAllRunbooks(repo)
		if n.State != domain.NoteActive || headOf(t, repo) != head || len(all) > 2 || (name != "the title was taken" && len(all) != 1) {
			t.Errorf("%s: note %s, %d runbooks, head moved %v", name, n.State, len(all), headOf(t, repo) != head)
		}
	}
}

func rewriteQueue(t *testing.T, repo, proj string, f func(*store.DreamProposal)) {
	t.Helper()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		q, err := store.LoadDreamProposals(repo)
		if err != nil {
			return "", err
		}
		f(&q[0])
		return "cerne: queue", store.SaveDreamProposals(repo, q)
	}); err != nil {
		t.Fatal(err)
	}
}

// F-0734 crit. 2, 5
func TestAcceptDream_ARunbookOfTheSessionsAndTheErratumOfOne(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	old := seedRunbook(t, repo, proj, "Deploy the API")
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "runbook", Title: "Run the tests", Text: runbookBody(repo, 3), Reason: "r"},
		store.DreamProposal{Kind: "errata", Target: old.ID, Text: "S2 takes a flag now.", Reason: "r"},
		store.DreamProposal{Kind: "errata", Target: old.ID, Text: "Another one.", Reason: "r"})
	got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if rb, err := store.LoadRunbook(repo, got.ID); err != nil || rb.Title != "Run the tests" {
		t.Fatalf("%+v, %v", rb, err)
	}
	if got, err := AcceptDream(repo, proj, cache, nil, "2", "", "", ""); err != nil || got.ID != old.ID {
		t.Fatalf("errata = %+v, %v", got, err)
	}
	if doc, _ := store.LoadErrata(repo, old.ID); !strings.Contains(doc, "S2 takes a flag now.") {
		t.Errorf("errata = %q", doc)
	}
	if e := dreamEvent(t, repo, "dream.accepted"); e.Payload["chars_before"] != "0" || e.Payload["notes_out"] != "0" {
		t.Errorf("event %+v", e)
	}
	if _, err := TransitionRunbook(repo, proj, old.ID, "", "gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "3", "", "", ""); !errors.Is(err, ErrDreamStale) {
		t.Errorf("errata of a retired runbook = %v", err)
	}
}

// F-0734 crit. 6, 7
func TestDreamViews_ARunbookProposal(t *testing.T) {
	repo, proj, cache, note := runbookQueued(t, "")
	if err := os.WriteFile(filepath.Join(proj, "doc.md"), []byte("See N-0001.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, proj, "add", "doc.md")
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 {
		t.Fatalf("%+v, %v", views, err)
	}
	v := views[0]
	if !slices.Equal(v.CitedFiles, []string{"doc.md"}) || !slices.Equal(v.NoteTriggers, note.When) || !strings.Contains(v.Current, "Tag, push, check.") {
		t.Errorf("view %+v", v)
	}
	if got := SumDreamNotes(views); got.Leave != 1 || got.Enter != 0 || got.After != 0 {
		t.Errorf("sums %+v", got)
	}

	repo, proj, cache, _ = runbookQueued(t, "Kept text.")
	views, err = DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 {
		t.Fatalf("%+v, %v", views, err)
	}
	if got := SumDreamNotes(views); got.Enter != 1 || got.After != len("Kept text.") || views[0].NoteTriggers != nil {
		t.Errorf("mixed: sums %+v, triggers %v", got, views[0].NoteTriggers)
	}
}

// F-0734 crit. 3
func TestDreamViews_TheErratumOfARunbook(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "errata", Target: rb.ID, Text: "More.", Reason: "r", From: store.DreamFromNotes})
	views, err := DreamViews(repo, proj, cache, nil)
	if err != nil || len(views) != 1 {
		t.Fatalf("%+v, %v", views, err)
	}
	v := views[0]
	if v.Stale() || v.TargetTitle != rb.Title || !strings.Contains(v.Current, "S3.") || len(v.Notes) != 0 || SumDreamNotes(views) != (DreamNotesTotals{}) {
		t.Errorf("view %+v", v)
	}
}

// F-0734 crit. 8
func TestDreamResultOf_RunbooksAndTheirRuns(t *testing.T) {
	ev := func(h int, entity, typ string, payload map[string]string) domain.Event {
		return dreamEv(dreamT0.Add(time.Duration(h)*time.Hour), entity, typ, payload)
	}
	run := func(h int, work, rb string, states ...string) []domain.Event {
		out := []domain.Event{ev(h, work, "work.started", map[string]string{"runbook": rb})}
		for _, s := range states {
			out = append(out, ev(h, work, "run.step", map[string]string{"state": s}))
		}
		return out
	}
	events := run(1, "W-0001", "RB-0001", "ok") // before the accept: not counted
	events = append(events,
		ev(2, "RB-0001", "dream.accepted", map[string]string{"kind": "runbook", "notes_out": "1", "notes_in": "0", "chars_before": "90", "chars_after": "0"}),
		ev(2, "RB-0002", "dream.accepted", map[string]string{"kind": "runbook", "note": "N-0009", "chars_before": "50", "chars_after": "10"}))
	events = append(events, run(3, "W-0002", "RB-0001", "ok", "ok")...)
	events = append(events, ev(3, "W-0002", "work.done", nil))
	events = append(events, run(4, "W-0003", "RB-0002", "ok", "pare")...)
	events = append(events, run(5, "W-0004", "RB-0002")...)       // open: neither
	events = append(events, run(6, "W-0005", "RB-0007", "ok")...) // not one of the dreaming
	events = append(events, ev(7, "F-0001", eventNoteFeedback, map[string]string{"helped": "N-0009"}))
	got := DreamResultOf(events, dreamT0, dreamT0.Add(48*time.Hour))
	want := DreamResult{Runbooks: 2, Runs: 3, RunsOK: 1, RunsFailed: 1, CharsBefore: 140, CharsAfter: 10, Answered: true, Helped: 1}
	if got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("result = %+v, want %+v", got, want)
	}
}

// F-0734 crit. 8: the erratum of a runbook corrects no note.
func TestDreamResultOf_TheErratumOfARunbookIsNotANote(t *testing.T) {
	events := []domain.Event{
		dreamEv(dreamT0, "RB-0001", "dream.accepted", map[string]string{"kind": "errata", "target": "RB-0001", "notes_out": "0", "notes_in": "0", "chars_before": "0", "chars_after": "0"}),
		dreamEv(dreamT0.Add(time.Hour), "F-0001", eventNoteFeedback, map[string]string{"helped": "RB-0001"}),
	}
	got := DreamResultOf(events, dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour*2))
	if got == nil || *got != (DreamResult{}) {
		t.Fatalf("result = %+v", got)
	}
}

// F-0734 crit. 4: a step is a line of the procedure that opens with its number;
// "S3 bucket" in a sentence is none.
func TestDreamRunbookDrop_CountsOnlyRealSteps(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	h := doclang.Sections(doclang.Runbook, store.DocsLanguage(repo))
	body := func(procedure string) string {
		parts := []string{"Copy to the S3 bucket of the S2 host.", "S4 access.", procedure, "Check.", "Undo."}
		var b strings.Builder
		for i, p := range parts {
			b.WriteString("## " + h[i] + "\n\n" + p + "\n\n")
		}
		return b.String()
	}
	for name, c := range map[string]struct{ procedure, drop string }{
		"prose":              {"Upload to the S3 bucket.\nS3 bucket holds it, then the S2 host and the S1 tier.\nS5 glacier too.", DreamDropFewSteps},
		"one step and prose": {"S1. upload to the S3 bucket.\nS2 host takes it.", DreamDropFewSteps},
		"in a fence":         {"```\nS1. a\nS2. b\nS3. c\n```", DreamDropFewSteps},
		"a repeated number":  {"S1. a\nS1. b\nS2. c", DreamDropFewSteps},
		"plain":              {"S1. a\nS2) b\nS3: c", ""},
		"lists and bold":     {"- **S1** a\n2. S2 — b\n* S3 - c", ""},
		"headings":           {"### S1 — a\n\nrun\n\n### S2 b\n\n### S3.1 c", ""},
	} {
		if got := dreamRunbookDrop(repo, "Upload", body(c.procedure)); got != c.drop {
			t.Errorf("%s: %q, want %q", name, got, c.drop)
		}
	}
}

// F-0734 crit. 4: titles compare with their spaces normalized, and a second open
// proposal of one title is dropped at the ingest, in both passes.
func TestDreamRunbook_TitlesCompareBySpacesAndDoNotRepeat(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	seedRunbook(t, repo, proj, "Deploy  the API")
	if got := dreamRunbookDrop(repo, "deploy the\tapi ", runbookBody(repo, 3)); got != DreamDropTitleTaken {
		t.Errorf("active runbook: %q", got)
	}
	raw := dreamRaw(func(r *RawDreamProposal) { r.Kind, r.Title, r.Text = "runbook", "Run the tests", runbookBody(repo, 3) })
	again := raw
	again.Title = "run  the Tests"
	got, err := IngestDream(repo, proj, t.TempDir(), dreamPassOf(), nil, []RawDreamProposal{raw, again}, DreamRun{}, time.Now())
	if err != nil || len(got.Project) != 1 || got.Dropped[DreamDropAlready] != 1 {
		t.Fatalf("same answer: %+v, %v", got, err)
	}
	if got, err = IngestDream(repo, proj, t.TempDir(), dreamPassOf(), nil, []RawDreamProposal{again}, DreamRun{}, time.Now()); err != nil || len(got.Project) != 0 || got.Dropped[DreamDropAlready] != 1 {
		t.Fatalf("a later pass: %+v, %v", got, err)
	}
}

// F-0734 crit. 4
func TestFilterDreamNotes_OneOpenRunbookPerTitle(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	body := runbookBody(repo, 3)
	of := func(note, title string) string {
		return `{"kind":"runbook","target":"` + note + `","title":"` + title + `","text":` + strconv.Quote(body) + `,"removed":[],"reason":"r"}`
	}
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, "["+of("N-0001", "Retry a call")+","+of("N-0002", "retry  a  call")+"]")
	if len(kept) != 1 || len(dropped[DreamDropAlready]) != 1 {
		t.Fatalf("kept %+v, dropped %v", kept, dropped)
	}
}

// F-0734 crit. 5, 7: a note the person kept beside a look-alike still shortens,
// and no refusal of the accept names a flag it does not have.
func TestAcceptDream_AShorterNoteKeptBesideALookAlike(t *testing.T) {
	twin := func(t *testing.T, repo, proj, title string) {
		t.Helper()
		if _, err := CreateNote(repo, proj, title, "a twin", nil, nil, nil, nil, "", nil, false, true); err != nil {
			t.Fatal(err)
		}
	}
	repo, proj, cache, _ := runbookQueued(t, "Only the owner tags.")
	twin(t, repo, proj, "Release by hand")
	if got, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err != nil || got.Note == "" {
		t.Fatalf("runbook: %+v, %v", got, err)
	}

	repo, proj, _ = newFeatureBackend(t)
	cache = t.TempDir()
	n := dreamNote(t, repo, proj, "Alpha vocabulary")
	twin(t, repo, proj, "Alpha vocabulary")
	twin(t, repo, proj, "Payments go through the queue")
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "supersede", Target: n.ID, Title: "Payments go through the queue", Text: "Shorter.", Reason: "r"},
		store.DreamProposal{Kind: "supersede", Target: n.ID, Text: "Shorter.", Reason: "r"})
	_, err := AcceptDream(repo, proj, cache, nil, "1", "", "", "")
	if !errors.Is(err, ErrSimilarExists) || strings.Contains(err.Error(), "--") || !strings.Contains(err.Error(), "cerne dream reject 1") {
		t.Errorf("a new title like another note: %v", err)
	}
	if _, err := AcceptDream(repo, proj, cache, nil, "2", "", "", ""); err != nil {
		t.Errorf("shortened with its own title: %v", err)
	}
}

// F-0734: whatever a note rule suggests for another command, the accept says
// its own way out.
func TestDreamAcceptError_NamesNoFlag(t *testing.T) {
	for _, err := range []error{
		&NearComponentError{Component: "clii", Near: "cli"},
		fmt.Errorf("%w: add --component glossary", domain.ErrForbidNotGlossary),
	} {
		got := dreamAcceptError(err, "3", dreamKindRunbook)
		if strings.Contains(got.Error(), "--") || !strings.Contains(got.Error(), "cerne dream reject 3") || !errors.Is(got, errors.Unwrap(err)) && !errors.Is(got, err) {
			t.Errorf("%v -> %v", err, got)
		}
	}
	plain := errors.New("disk full")
	if got := dreamAcceptError(plain, "3", dreamKindRunbook); got != plain {
		t.Errorf("an error with no flag is kept: %v", got)
	}
}

// runbookWritingAsks is what both requests ask of the text of a runbook, so
// that a fresh agent has nothing to invent.
var runbookWritingAsks = []string{
	"open it first: its text is in .docs/current/runbooks/ (or 'cerne show RB-0001')",
	"only what that text lacks",
	"which of its steps it adds to or corrects",
	"say so in left_out",
	"only this text, nobody to ask, and a shell that forgets variables",
	"length is not a defect",
	"Check against the code every command, flag, path, address and on-screen text",
	"could not run says so in its step",
	"Give whole what must exist",
	"never described",
	"Say what starts out empty",
	"in the order they must run",
	"how to stop only that",
	"what proves the end, not on its first sign",
	"what a wrong result looks like",
	"a person's act",
	"leaves out of date, and with the cleanup",
}
