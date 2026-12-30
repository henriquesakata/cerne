package server

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamServer is a project with one note, an instruction file, a project
// proposal that supersedes the note (#1), an instruction one (#2) and a personal one in the cache (p1).
func dreamServer(t *testing.T) (h http.Handler, repoDir, projDir string, note store.Note) {
	t.Helper()
	repoDir, projDir, _ = newGitBackend(t)
	t.Setenv("CERNE_ACTOR", "human")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	note, err := app.CreateNote(repoDir, projDir, "Test command", "Run make test.", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "AGENTS.md"), []byte("# Rules\nRun `make test` before you push.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := store.DreamProposal{Count: 3, Sessions: []string{"s1", "s2", "s3"}, Status: store.DreamOpen, Reason: "repeated",
		Excerpts: []store.DreamExcerpt{{Session: "s1", Text: "always go test"}}}
	one, two, three := base, base, base
	one.N, one.Kind, one.Scope, one.Target, one.Text = 1, "supersede", "project", note.ID, "Run go test."
	two.N, two.Kind, two.Scope, two.Text = 1, "new", "personal", "Answer in Portuguese."
	three.N, three.Kind, three.Scope, three.Target, three.Line, three.Text = 2, "instruction", "project", "AGENTS.md", "Run `make test` before you push.", "Run `go test ./...` before you push."
	err = app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{one, three})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(filepath.Dir(repoDir), []store.DreamProposal{two}); err != nil {
		t.Fatal(err)
	}
	return New(repoDir, projDir, ""), repoDir, projDir, note
}

// F-0618 crit. 9
func TestDreamRoutes_ListShowsWhatEachProposalWouldChange(t *testing.T) {
	h, _, _, note := dreamServer(t)
	var got struct {
		Proposals []struct {
			store.DreamProposal
			Current string `json:"current"`
		} `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got); rec.Code != http.StatusOK || len(got.Proposals) != 3 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	p := got.Proposals
	if p[0].Target != note.ID || !strings.Contains(p[0].Current, "Run make test.") || p[0].Count != 3 || len(p[0].Excerpts) != 1 || p[0].Excerpts[0].Session != "s1" {
		t.Errorf("note proposal = %+v; want the current note body, the count and the excerpt with its session", p[0])
	}
	if p[2].Scope != "personal" || p[2].Current != "" {
		t.Errorf("personal proposal = %+v", p[2])
	}
	if p[1].Current != "Run `make test` before you push." {
		t.Errorf("instruction proposal current = %q; want the line as the file has it", p[1].Current)
	}
}

// F-0618 crit. 9
func TestDreamRoutes_AcceptAndReject(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	var out struct {
		ID   string `json:"id"`
		Diff string `json:"diff"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/accept", "", &out); rec.Code != http.StatusOK || out.ID == "" || out.ID == note.ID {
		t.Fatalf("accept #1 = %d %s", rec.Code, rec.Body)
	}
	if old, _ := store.LoadNote(repoDir, note.ID); old.SupersededBy != out.ID {
		t.Fatalf("the old note = %+v; want it superseded by %s", old, out.ID)
	}
	var e map[string]any
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/accept", "", &e); rec.Code != http.StatusConflict {
		t.Fatalf("accept twice = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/9/accept", "", &e); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/2/accept", "", &out); rec.Code != http.StatusOK || !strings.Contains(out.Diff, "+Run `go test ./...` before you push.") {
		t.Fatalf("accept instruction = %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(projDir, "AGENTS.md")); !strings.Contains(string(b), "go test ./...") {
		t.Fatalf("AGENTS.md = %q", b)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/p1/reject", `{"reason":"mine only"}`, &e); rec.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", rec.Code, rec.Body)
	}
	var left struct {
		Proposals []store.DreamProposal `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &left); rec.Code != http.StatusOK || len(left.Proposals) != 0 {
		t.Fatalf("GET after every decision = %d %s", rec.Code, rec.Body)
	}
}

// F-0723 crit. 13: a proposal without a title of its own is listed by its
// target note's title; a merge by the first one, a deleted note by none.
func TestDreamRoutes_ListNamesTheTargetNote(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	other, err := app.CreateNote(repoDir, projDir, "Lint command", "Run the linter before the push.", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	add := func(n int, kind, target string) store.DreamProposal {
		return store.DreamProposal{N: n, Kind: kind, Scope: "project", Target: target, Text: "x", Status: store.DreamOpen}
	}
	err = app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{
			add(1, "errata", note.ID), add(2, "merge", other.ID+","+note.ID), add(3, "retire", "N-9999"), add(4, "instruction", "AGENTS.md"),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Proposals []struct {
			TargetTitle string `json:"target_title"`
		} `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got); rec.Code != http.StatusOK || len(got.Proposals) != 5 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	for i, want := range []string{"Test command", "Lint command", "", "", ""} {
		if got.Proposals[i].TargetTitle != want {
			t.Errorf("proposal %d: target_title = %q, want %q", i+1, got.Proposals[i].TargetTitle, want)
		}
	}
}

// F-0723 crit. 4: the personal queue lives in the cache and moves no HEAD, so
// the watcher follows its file: a pass that left only personal proposals, or a
// decision made in the terminal, reaches the open pages.
func TestWatcherFollowsThePersonalDreamQueue(t *testing.T) {
	_, repoDir, _, _ := dreamServer(t)
	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	hub := newMultiHub(ctx.Done())
	events := hub.subscribe()
	go watchHeadMulti(ctx, hub, "proj-a", repoDir, 10*time.Millisecond, head)
	select {
	case e := <-events:
		t.Fatalf("%+v with nothing changed", e)
	case <-time.After(200 * time.Millisecond):
	}
	if err := store.SavePersonalDream(filepath.Dir(repoDir), nil); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-events:
		if e.kind != "change" || e.pid != "proj-a" {
			t.Fatalf("event = %+v, want a change of proj-a", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event after the personal queue changed")
	}
}

// F-0724 crit. 8, 10: the route brings, for a proposal of the notes, its
// evidence, the use of the note and who cites it; a stale one says why, goes
// last and is refused with a conflict; one of the sessions has none of it.
func TestDreamRoutes_AProposalOfTheNotes(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	other, err := app.CreateNote(repoDir, projDir, "Lint command", "Run the linter; see "+note.ID+".", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	of := func(n int, id string) store.DreamProposal {
		hash, err := store.ReviewContentHash(repoDir, "note", id)
		if err != nil {
			t.Fatal(err)
		}
		return store.DreamProposal{N: n, Kind: "supersede", Scope: "project", Target: id, Text: "Short.", Gist: "g", Reason: "r", Removed: []string{"the rest"}, From: store.DreamFromNotes,
			Proof: []store.DreamProof{{File: "a.go", Text: "func Retry()"}}, NoteHashes: map[string]string{id: hash}, Sessions: []string{}, Excerpts: []store.DreamExcerpt{}, Status: store.DreamOpen}
	}
	sessions := store.DreamProposal{N: 3, Kind: "retire", Scope: "project", Target: note.ID, Text: "x", Status: store.DreamOpen, Count: 3, Sessions: []string{"s1", "s2", "s3"}}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{of(1, other.ID), of(2, note.ID), sessions})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddErrata(repoDir, projDir, other.ID, "it changed", "human"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Proposals []map[string]any `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got); rec.Code != http.StatusOK || len(got.Proposals) != 4 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	live, plain, stale := got.Proposals[0], got.Proposals[1], got.Proposals[3]
	if live["n"] != 2.0 || live["from"] != "notes" || live["proof"] == nil || live["removed"] == nil || live["notes"] == nil || live["cited_docs"].([]any)[0] != other.ID || live["target_title"] != "Test command" {
		t.Errorf("proposal of the notes = %v", live)
	}
	for _, k := range []string{"from", "proof", "removed", "notes", "cited_docs", "cites_unread", "stale_why", "unmeasured"} {
		if v, ok := plain[k]; ok {
			t.Errorf("a proposal of the sessions carries %s = %v", k, v)
		}
	}
	if stale["n"] != 1.0 || stale["stale_note"] != other.ID || stale["stale_why"] != "changed" {
		t.Errorf("stale = %v", stale)
	}
	var e map[string]any
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/accept", "", &e); rec.Code != http.StatusConflict {
		t.Errorf("accept the stale one = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/reject", "{}", &e); rec.Code != http.StatusOK {
		t.Errorf("reject the stale one = %d %s", rec.Code, rec.Body)
	}
}

// F-0730 crit. 4, 5, 6: the route brings what the cards answered about each note
// of a proposal of the notes, and says when it could not read it.
func TestDreamRoutes_WhatTheCardsAnswered(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	other, err := app.CreateNote(repoDir, projDir, "Lint command", "Run the linter before the push.", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	p := store.DreamProposal{N: 1, Kind: "merge", Scope: "project", Target: note.ID + "," + other.ID, Text: "Both.", Gist: "g", Reason: "r", From: store.DreamFromNotes,
		NoteHashes: map[string]string{}, Sessions: []string{}, Excerpts: []store.DreamExcerpt{}, Status: store.DreamOpen}
	for _, id := range []string{note.ID, other.ID} {
		if p.NoteHashes[id], err = store.ReviewContentHash(repoDir, "note", id); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{p})
	}); err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent("F-0001", "feature.note_feedback", map[string]string{"helped": note.ID, "noise": "", "contexts": `{"` + note.ID + `":["prompt"]}`}, "human")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Proposals []map[string]any `json:"proposals"`
	}
	get := func() map[string]any {
		got.Proposals = nil
		if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got); rec.Code != http.StatusOK || len(got.Proposals) == 0 {
			t.Fatalf("GET = %d %s", rec.Code, rec.Body)
		}
		for _, v := range got.Proposals {
			if v["from"] == "notes" {
				return v
			}
		}
		t.Fatal("no proposal of the notes")
		return nil
	}
	v := get()
	notes := v["notes"].([]any)
	a, b := notes[0].(map[string]any), notes[1].(map[string]any)
	if a["helped"] != 1.0 || a["noise"] != 0.0 || a["feedback"].([]any)[0].(map[string]any)["context"] != "prompt" {
		t.Errorf("answered note = %v", a)
	}
	if ids, _ := a["helped_cards"].([]any); len(ids) != 1 || ids[0] != "F-0001" {
		t.Errorf("cards of the answered note = %v", a)
	}
	for _, key := range []string{"helped_cards", "noise_cards"} {
		if _, has := b[key]; has {
			t.Errorf("unanswered note has %s: %v", key, b)
		}
	}
	if _, has := b["feedback"]; has || b["helped"] != 0.0 || b["noise"] != 0.0 {
		t.Errorf("unanswered note = %v", b)
	}
	if _, has := v["feedback_unread"]; has {
		t.Errorf("feedback_unread on a read log: %v", v)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "events", "torn.ndjson"), []byte(`{"type":"feature.note_feedback","ent`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := get(); v["feedback_unread"] != true {
		t.Errorf("feedback_unread = %v", v["feedback_unread"])
	}
}

// F-0735 crit. 5, 6: the list carries the question, both sides and what is read
// about each; the accept takes the side that holds and says what to edit.
func TestDreamRoutes_Conflict(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	p := store.DreamProposal{N: 3, Kind: "conflict", Scope: "project", From: store.DreamFromNotes, Status: store.DreamOpen, Target: note.ID,
		Question: "make test or go test?", Reason: "Two commands.", Sessions: []string{}, Excerpts: []store.DreamExcerpt{},
		Sides: []store.DreamSide{{ID: note.ID, Quote: "Run make test.", Other: "Run `make test`."}, {ID: "AGENTS.md", Quote: "Run `make test` before you push.", Other: "Run go test.", Gist: "g"}}}
	hash, err := store.ReviewContentHash(repoDir, "note", note.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.NoteHashes = map[string]string{note.ID: hash}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{p})
	}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Proposals []app.DreamView `json:"proposals"`
	}
	doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got)
	v := got.Proposals[0]
	if v.Kind != "conflict" {
		v = got.Proposals[len(got.Proposals)-2] // the personal queue goes last
	}
	if v.Question == "" || len(v.Sides) != 2 || len(v.SidesSeen) != 2 || v.SidesSeen[0].Title != "Test command" || !strings.Contains(v.SidesSeen[0].Current, "Run make test.") || v.SidesSeen[1].Line != 2 || v.Stale() {
		t.Fatalf("view = %+v", v)
	}
	var out struct {
		Edit  string `json:"edit"`
		Error string `json:"error"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", "", &out); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(out.Error, "--keep AGENTS.md") {
		t.Fatalf("accept with no side = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", `{"keep":"`+note.ID+`"}`, &out); rec.Code != http.StatusOK || !strings.Contains(out.Edit, "AGENTS.md was not changed: from line 2 on, replace") {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
}

// F-0740 crit. 5, 6: the list carries the condition and the two texts, and the
// accept of "both" answers with the two notes it created.
func TestDreamRoutes_ConflictEachInItsCase(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	other, err := app.CreateNote(repoDir, projDir, "Release command", "Run make release.", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	p := store.DreamProposal{N: 3, Kind: "conflict", Scope: "project", From: store.DreamFromNotes, Status: store.DreamOpen, Target: note.ID + "," + other.ID,
		Question: "Which command?", Reason: "Two commands.", When: "CI or a laptop.", Sessions: []string{}, Excerpts: []store.DreamExcerpt{}, NoteHashes: map[string]string{}}
	for _, id := range []string{note.ID, other.ID} {
		hash, err := store.ReviewContentHash(repoDir, "note", id)
		if err != nil {
			t.Fatal(err)
		}
		p.NoteHashes[id] = hash
		p.Sides = append(p.Sides, store.DreamSide{ID: id, Quote: "q", Other: "o", Own: &store.DreamOwn{Text: id + " in its case."}})
	}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{p})
	}); err != nil {
		t.Fatal(err)
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &struct{}{}); !strings.Contains(rec.Body.String(), `"when": "CI or a laptop."`) || !strings.Contains(rec.Body.String(), `"own": {`) {
		t.Fatalf("list = %s", rec.Body)
	}
	var out struct {
		ID     string   `json:"id"`
		Also   string   `json:"also"`
		Record []string `json:"record"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", `{"keep":"both"}`, &out); rec.Code != http.StatusOK || out.ID == "" || out.Also == "" || out.ID == out.Also || !strings.Contains(rec.Body.String(), `"record"`) {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
}

// F-0736 crit. 4, 5: the list carries the check, the accept answers with the
// card it opened, and a second check of the note waits for it (409).
func TestDreamRoutes_Check(t *testing.T) {
	h, _, _ := dreamCheckServer(t)
	var got struct {
		Proposals []app.DreamView `json:"proposals"`
	}
	doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got)
	i := slices.IndexFunc(got.Proposals, func(v app.DreamView) bool { return v.N == 3 && v.Kind == "check" })
	if i < 0 || got.Proposals[i].Check == nil || got.Proposals[i].Check.Where != "cmd" || got.Proposals[i].Stale() {
		t.Fatalf("list = %+v", got.Proposals)
	}
	var out struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", "", &out); rec.Code != http.StatusOK || !strings.HasPrefix(out.ID, "F-") {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/4/accept", "", &out); rec.Code != http.StatusConflict || !strings.Contains(out.Error, "is not done") {
		t.Fatalf("second = %d %s", rec.Code, rec.Body)
	}
}

// B-0169: the queue says which modules a check waits an answer for, and the
// accept takes the answer.
func TestDreamRoutes_CheckModule(t *testing.T) {
	h, repoDir, projDir := dreamCheckServer(t)
	proj, err := store.LoadProject(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	proj.Modules = []string{"one", "commons"}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) { return "cerne: modules", store.SaveProject(repoDir, proj) }); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Proposals []app.DreamView `json:"proposals"`
	}
	doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got)
	if len(got.Proposals) == 0 || !slices.Equal(got.Proposals[0].Modules, proj.Modules) {
		t.Fatalf("list = %+v", got.Proposals)
	}
	var out struct {
		ID string `json:"id"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", "", &out); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("no module = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", `{"module":"commons"}`, &out); rec.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	if f, err := store.LoadFeature(repoDir, out.ID); err != nil || f.Module != "commons" {
		t.Errorf("%+v %v", f, err)
	}
}

// B-0170: the same for the capability.
func TestDreamRoutes_CheckCapability(t *testing.T) {
	h, repoDir, projDir := dreamCheckServer(t)
	for _, title := range []string{"A", "B"} {
		if _, err := app.CreateCapability(repoDir, projDir, title, ""); err != nil {
			t.Fatal(err)
		}
	}
	var got struct {
		Proposals []app.DreamView `json:"proposals"`
	}
	doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got)
	if len(got.Proposals) == 0 || !slices.Equal(got.Proposals[0].Capabilities, []app.DreamCapability{{ID: "C-0001", Path: "A"}, {ID: "C-0002", Path: "B"}}) {
		t.Fatalf("list = %+v", got.Proposals)
	}
	var out struct {
		ID string `json:"id"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", "", &out); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("no capability = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", `{"capability":"C-0002"}`, &out); rec.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	if f, err := store.LoadFeature(repoDir, out.ID); err != nil || !slices.Equal(f.Capabilities, []string{"C-0002"}) {
		t.Errorf("%+v %v", f, err)
	}
}

// F-0738 crit. 2, 3, 12, 13: the open list brings how many were accepted and
// rejected, of both queues, and none of them; they have a route of their own.
func TestDreamRoutes_TheDecidedOnes(t *testing.T) {
	h, _, _, _ := dreamServer(t)
	counts := func(open, accepted, rejected int) {
		t.Helper()
		var q struct {
			Proposals          []store.DreamProposal `json:"proposals"`
			Accepted, Rejected *int
		}
		if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &q); rec.Code != http.StatusOK || q.Accepted == nil || q.Rejected == nil {
			t.Fatalf("GET = %d %s", rec.Code, rec.Body)
		}
		if len(q.Proposals) != open || *q.Accepted != accepted || *q.Rejected != rejected {
			t.Errorf("%d open, %d accepted, %d rejected; want %d, %d, %d", len(q.Proposals), *q.Accepted, *q.Rejected, open, accepted, rejected)
		}
	}
	var raw map[string]any
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/decided", "", &raw); rec.Code != http.StatusOK || !reflect.DeepEqual(raw, map[string]any{"proposals": []any{}}) {
		t.Fatalf("no decision yet = %d %s; want an empty list, never null", rec.Code, rec.Body)
	}
	counts(3, 0, 0)
	var out struct {
		ID string `json:"id"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/accept", "", &out); rec.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	counts(2, 1, 0)
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/p1/reject", `{"reason":"mine only"}`, &raw); rec.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", rec.Code, rec.Body)
	}
	counts(1, 1, 1)
	var got struct {
		Proposals []struct {
			store.DreamProposal
			Result  string  `json:"result"`
			Current *string `json:"current"`
		} `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/decided", "", &got); rec.Code != http.StatusOK || len(got.Proposals) != 2 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	if p := got.Proposals[0]; p.Scope != "personal" || p.Status != store.DreamRejected || p.RejectReason != "mine only" {
		t.Errorf("newest = %+v", p)
	}
	if p := got.Proposals[1]; p.N != 1 || p.Status != store.DreamAccepted || p.Result != out.ID {
		t.Errorf("accepted = %+v, want the result %s", p, out.ID)
	}
}

// dreamCheckServer serves a project whose queue is two checks, 3 and 4, of one note.
func dreamCheckServer(t *testing.T) (h http.Handler, repo, proj string) {
	t.Helper()
	h, repoDir, projDir, note := dreamServer(t)
	if err := os.MkdirAll(filepath.Join(projDir, "cmd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "cmd", "a.go"), []byte("package cmd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "cmd/a.go"}} {
		if out, err := exec.Command("git", append([]string{"-C", projDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	hash, err := store.ReviewContentHash(repoDir, "note", note.ID)
	if err != nil {
		t.Fatal(err)
	}
	check := func(n int, title string) store.DreamProposal {
		return store.DreamProposal{N: n, Kind: "check", Scope: "project", From: store.DreamFromNotes, Status: store.DreamOpen, Target: note.ID, Title: title,
			Reason: "A test can read it.", Sessions: []string{}, Excerpts: []store.DreamExcerpt{}, NoteHashes: map[string]string{note.ID: hash},
			Proof: []store.DreamProof{{Note: note.ID, Text: "Run make test."}},
			Check: &store.DreamCheck{Rule: "Every file has a package line.", How: "test", Where: "cmd", Message: "Add it.", Passes: "package cmd", Fails: "func f() {}"}}
	}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{check(3, "Check the package line"), check(4, "Another one")})
	}); err != nil {
		t.Fatal(err)
	}
	return h, repoDir, projDir
}

// B-0171: the page of a card an accepted check opened reads that the dreaming
// created it, also in the read mode another computer sees; another card does not.
func TestFeatureDetail_CreatedByTheDreaming(t *testing.T) {
	h, _, _ := dreamCheckServer(t)
	var card struct {
		ID string `json:"id"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", "", &card); rec.Code != http.StatusOK {
		t.Fatalf("accept = %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Dreamed *app.DreamOrigin `json:"dreamed"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/features/"+card.ID, "", &got); rec.Code != http.StatusOK || got.Dreamed == nil {
		t.Fatalf("detail = %d %s", rec.Code, rec.Body)
	}
	for _, r := range dataRoutes() {
		if r.method+" "+r.pattern == "GET /features/{id}" && !r.remote {
			t.Error("the detail is local only: another computer would not see the origin")
		}
	}
}

// F-0801 crit. 15: the count of the notes that wait has a route of its own, and
// is 0 with the dreaming off.
func TestDreamRoutes_NotesDue(t *testing.T) {
	h, repoDir, projDir, _ := dreamServer(t)
	waiting := func(want int) {
		t.Helper()
		var got struct{ Waiting *int }
		if rec := doJSON(t, h, http.MethodGet, "/api/dream/due", "", &got); rec.Code != http.StatusOK || got.Waiting == nil || *got.Waiting != want {
			t.Fatalf("GET = %d %s; want %d waiting", rec.Code, rec.Body, want)
		}
	}
	n, err := app.CreateNote(repoDir, projDir, "Whales sing in the deep", "body", nil, nil, nil, nil, "", nil, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("project_id = \"p\"\nbackend = \"/srv/p.git\"\n[dream]\nenabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waiting(0)
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		for _, card := range []string{"F-0901", "F-0902"} {
			if err := store.AppendEvent(repoDir, domain.NewEvent(card, "feature.note_feedback", map[string]string{"noise": n.ID, "contexts": "{}"}, "human")); err != nil {
				return "", err
			}
		}
		return "cerne: answers", nil
	}); err != nil {
		t.Fatal(err)
	}
	waiting(1)
	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	waiting(0)
}
