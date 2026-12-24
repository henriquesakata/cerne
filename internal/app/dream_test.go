package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

var dreamNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

// dreamTranscript writes a synthetic Claude Code transcript for a session of
// the project at projDir, under the root, in the main checkout's folder (or
// a worktree's when wt is set).
func dreamTranscript(t *testing.T, root, projDir, wt, session string, age time.Duration, lines ...string) {
	t.Helper()
	slug := dreamSlug(projDir)
	if wt != "" {
		slug += "--claude-worktrees-" + wt
	}
	path := filepath.Join(root, "projects", slug, session+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := dreamNow.Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func dreamSaid(text string) string {
	return `{"type":"user","message":{"content":"` + text + `"}}`
}

func dreamFailed(id, command, errText string) []string {
	return []string{
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"` + id + `","name":"Bash","input":{"command":"` + command + `"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","is_error":true,"content":"` + errText + `"}]}}`,
	}
}

// F-0618 crit. 1
func TestBuildDreamPass_DigestsHoldSpeechFailuresMissesAndNotes(t *testing.T) {
	root, projDir, cache := t.TempDir(), t.TempDir(), t.TempDir()
	dreamTranscript(t, root, projDir, "", "sess-main", 24*time.Hour,
		append([]string{dreamSaid("use  go   test, not make")}, dreamFailed("t1", "make test", "make: *** no rule")...)...)
	dreamTranscript(t, root, projDir, "feat-x", "sess-wt", 48*time.Hour, dreamSaid("hello from a worktree"))
	dreamTranscript(t, root, projDir, "", "sess-old", 30*24*time.Hour, dreamSaid("too old"))
	RecordSessionQuery(cache, dreamNow, "sess-main", "search", "cli", "agent", "deploy runbook", 0, nil)
	RecordSessionQuery(cache, dreamNow, "sess-main", "search", "cli", "agent", "found something", 2, nil)
	RecordSessionQuery(cache, dreamNow, "sess-wt", "ask", "cli", "agent", "someone else's miss", 0, nil)
	RecordNoteDeliveries(cache, dreamNow, DeliveryEdit, "x.go", "sess-main", []string{"N-0007", "N-0008"})

	pass, err := BuildDreamPass(cache, projDir, []string{root}, dreamNow, 7)
	if err != nil {
		t.Fatal(err)
	}
	if pass.Read != 2 || len(pass.Sessions) != 2 {
		t.Fatalf("pass read %d, kept %d sessions; want 2 and 2 (main + worktree, the old one is outside the window)", pass.Read, len(pass.Sessions))
	}
	var main DreamSession
	for _, s := range pass.Sessions {
		if s.ID == "sess-main" {
			main = s
		}
	}
	for _, want := range []string{
		"use go test, not make", "make test", "make: *** no rule", "deploy runbook", "N-0007", "N-0008",
	} {
		if !strings.Contains(main.Text, want) {
			t.Errorf("digest lacks %q:\n%s", want, main.Text)
		}
	}
	for _, not := range []string{"found something", "someone else's miss"} {
		if strings.Contains(main.Text, not) {
			t.Errorf("digest holds %q, which is not a miss of this session", not)
		}
	}
}

// F-0618 crit. 1: the agent's last reply of the turn enters the digest, one
// line, redacted like the rest: what the agent found out with no tool failing.
func TestBuildDreamPass_DigestHoldsTheAgentsLastReply(t *testing.T) {
	root, projDir, cache := t.TempDir(), t.TempDir(), t.TempDir()
	token := "ghp_" + "Qm7Rx2KpL9vT4nW8yZ1aB3cD5eF6gH7iJ0kL"
	dreamTranscript(t, root, projDir, "", "sess-doc", time.Hour,
		dreamSaid("read docs/ARCHITECTURE.md and add Peek"),
		`{"type":"assistant","message":{"content":[{"type":"text","text":"I could not read docs/ARCHITECTURE.md:\n  it does not exist. The deploy printed `+token+`."}]}}`,
	)
	pass, err := BuildDreamPass(cache, projDir, []string{root}, dreamNow, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(pass.Sessions) != 1 {
		t.Fatalf("kept %d sessions, want 1", len(pass.Sessions))
	}
	text := pass.Sessions[0].Text
	if !strings.Contains(text, "The agent answered:\n- I could not read docs/ARCHITECTURE.md: it does not exist.") {
		t.Errorf("digest lacks the agent's reply on one line:\n%s", text)
	}
	if strings.Contains(text, token) {
		t.Errorf("digest holds the token from the agent's reply:\n%s", text)
	}
}

// F-0618 crit. 1: a reply is cut at 400 characters after it is redacted, so a
// secret across the cut leaves no prefix in the digest.
func TestBuildDreamPass_ReplyCutAfterRedaction(t *testing.T) {
	root, projDir, cache := t.TempDir(), t.TempDir(), t.TempDir()
	token := "ghp_" + "Qm7Rx2KpL9vT4nW8yZ1aB3cD5eF6gH7iJ0kL"
	dreamTranscript(t, root, projDir, "", "sess-cut", time.Hour,
		dreamSaid("show me the deploy output"),
		`{"type":"assistant","message":{"content":[{"type":"text","text":"`+strings.Repeat("a", 390)+` `+token+` and more after it"}]}}`,
	)
	pass, err := BuildDreamPass(cache, projDir, []string{root}, dreamNow, 7)
	if err != nil {
		t.Fatal(err)
	}
	text := pass.Sessions[0].Text
	if strings.Contains(text, "ghp_Qm7") {
		t.Errorf("digest holds a prefix of the token cut across the 400-character limit:\n%s", text)
	}
	if !strings.Contains(text, strings.Repeat("a", 390)) {
		t.Errorf("digest lost the start of the reply:\n%s", text)
	}
}

// dreamPassOf is a pass of four sessions s1..s4, each with a line of its own.
func dreamPassOf() DreamPass {
	p := DreamPass{Days: 7, Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow, Read: 5}
	for _, id := range []string{"s1", "s2", "s3", "s4"} {
		p.Sessions = append(p.Sessions, DreamSession{ID: id, Text: "The person said:\n- always run go test, never make test (" + id + ")\n"})
	}
	return p
}

func dreamRaw(mod func(*RawDreamProposal)) RawDreamProposal {
	r := RawDreamProposal{
		Kind: "new", Scope: "project", Text: "Run go test, not make test.", Reason: "repeated",
		Excerpts: []RawDreamExcerpt{{"s1", "always run go test, never make test (s1)"}, {"s2", "always run go test, never make test (s2)"}, {"s3", "always run go test, never make test (s3)"}},
	}
	if mod != nil {
		mod(&r)
	}
	return r
}

// dreamParsed is the one proposal of an agent's JSON answer.
func dreamParsed(t *testing.T, reply string) RawDreamProposal {
	t.Helper()
	got, err := ParseDreamProposals(reply)
	if err != nil || len(got) != 1 {
		t.Fatalf("ParseDreamProposals = %v, %v", got, err)
	}
	return got[0]
}

func dreamInstr(text string) []lint.InstructionFile {
	return []lint.InstructionFile{{Path: "AGENTS.md", Text: text}}
}

func TestParseDreamProposals(t *testing.T) {
	arr := `[{"kind":"new","scope":"project","text":"x","excerpts":[{"session":"s1","text":"y"}]}]`
	for name, reply := range map[string]string{"bare": arr, "fenced": "```json\n" + arr + "\n```", "prose": "Here:\n" + arr + "\nDone."} {
		got, err := ParseDreamProposals(reply)
		if err != nil || len(got) != 1 || got[0].Kind != "new" || got[0].Excerpts[0].Session != "s1" {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for _, bad := range []string{"", "no json", `[{"kind":`} {
		if _, err := ParseDreamProposals(bad); !errors.Is(err, ErrDreamReply) {
			t.Errorf("%q: err = %v, want ErrDreamReply", bad, err)
		}
	}
}

// F-0618 crit. 3, 4
func TestFilterDreamProposals_KeepsTheGoodAndCountsDropsByReason(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	note, err := CreateNote(repo, mustProj(t, repo), "Existing note", "body", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	instr := dreamInstr("# Rules\nRun `make test` before you push.\nBe kind.\n")
	cases := []struct {
		name   string
		raw    RawDreamProposal
		reason string // "" = kept
	}{
		{"valid new", dreamRaw(nil), ""},
		{"valid errata", dreamRaw(func(r *RawDreamProposal) { r.Kind, r.Target = "errata", note.ID }), ""},
		{"valid personal", dreamRaw(func(r *RawDreamProposal) { r.Scope = "personal" }), ""},
		{"valid instruction", dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Target, r.Line, r.Text = "instruction", "AGENTS.md", "Run `make test` before you push.", "Run `go test ./...` before you push."
		}), ""},
		{"two sessions", dreamRaw(func(r *RawDreamProposal) { r.Excerpts = r.Excerpts[:2] }), DreamDropFewSessions},
		{"a repeated session is one", dreamRaw(func(r *RawDreamProposal) {
			r.Excerpts[2] = RawDreamExcerpt{"s1", "always run go test, never make test (s1)"}
		}), DreamDropFewSessions},
		{"declared sessions are not counted, only the ones an excerpt proves", dreamParsed(t,
			`[{"kind":"new","scope":"project","text":"x","sessions":["s1","s2","s3","s4"],"excerpts":[{"session":"s1","text":"always run go test, never make test (s1)"}]}]`), DreamDropFewSessions},
		{"excerpt session not read", dreamRaw(func(r *RawDreamProposal) { r.Excerpts[2] = RawDreamExcerpt{"zz", "x"} }), DreamDropSession},
		{"excerpt not literal", dreamRaw(func(r *RawDreamProposal) { r.Excerpts[0].Text = "always run go test never make test" }), DreamDropExcerpt},
		{"excerpt from another session", dreamRaw(func(r *RawDreamProposal) { r.Excerpts[0].Session = "s4" }), DreamDropExcerpt},
		{"no excerpt", dreamRaw(func(r *RawDreamProposal) { r.Excerpts = nil }), DreamDropNoExcerpt},
		{"no scope", dreamRaw(func(r *RawDreamProposal) { r.Scope = "" }), DreamDropScope},
		{"unknown scope", dreamRaw(func(r *RawDreamProposal) { r.Scope = "team" }), DreamDropScope},
		{"personal that is not new", dreamRaw(func(r *RawDreamProposal) { r.Scope, r.Kind, r.Target = "personal", "errata", note.ID }), DreamDropScope},
		{"unknown kind", dreamRaw(func(r *RawDreamProposal) { r.Kind = "delete" }), DreamDropKind},
		{"no text", dreamRaw(func(r *RawDreamProposal) { r.Text = " " }), DreamDropText},
		{"errata on a note that is not there", dreamRaw(func(r *RawDreamProposal) { r.Kind, r.Target = "errata", "N-9999" }), DreamDropTarget},
		{"merge of one note", dreamRaw(func(r *RawDreamProposal) { r.Kind, r.Target = "merge", note.ID }), DreamDropTarget},
		{"instruction file outside the list", dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Target, r.Line = "instruction", "README.md", "Be kind."
		}), DreamDropLine},
		{"instruction line not in the file", dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Target, r.Line = "instruction", "AGENTS.md", "Run `npm test` before you push."
		}), DreamDropLine},
		{"instruction that is personal", dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Scope, r.Target, r.Line = "instruction", "personal", "AGENTS.md", "Be kind."
		}), DreamDropScope},
	}
	var raw []RawDreamProposal
	want := map[string]int{}
	kept := 0
	for _, c := range cases {
		raw = append(raw, c.raw)
		if c.reason == "" {
			kept++
		} else {
			want[c.reason]++
		}
	}
	got, dropped, err := FilterDreamProposals(repo, dreamPassOf(), instr, raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != kept || !reflect.DeepEqual(dropped, want) {
		t.Fatalf("kept %d (want %d), dropped %v (want %v)", len(got), kept, dropped, want)
	}
	if first := got[0]; first.Count != 3 || len(first.Excerpts) != 3 || first.Status != store.DreamOpen || !reflect.DeepEqual(first.Sessions, []string{"s1", "s2", "s3"}) {
		t.Fatalf("first kept = %+v; want count 3, three excerpts, open, the cited sessions", first)
	}
}

func mustProj(t *testing.T, repo string) string {
	t.Helper()
	// newFeatureBackend returns projDir beside repoDir: repo is <base>/repo.
	return filepath.Join(filepath.Dir(repo), "proj")
}

// dreamTree hashes every file of dir outside .git, dream/ and events/: what a
// pass must leave exactly as it found it.
func dreamTree(t *testing.T, dir string, skip ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if err != nil || rel == ".git" || rel == "dream" || rel == "events" || slices.Contains(skip, rel) {
			if d != nil && d.IsDir() && rel != "." {
				return filepath.SkipDir
			}
			return err
		}
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			out[rel] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// F-0618 crit. 6, 13, 14
func TestIngestDream_QueuesProjectInTheBackendPersonalInTheCacheAndChangesNoNote(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	if _, err := CreateNote(repo, proj, "Existing note", "body", nil, nil, nil, nil, "", nil, false, false); err != nil {
		t.Fatal(err)
	}
	instrFile := filepath.Join(proj, "AGENTS.md")
	const instrText = "# Rules\nRun `make test` before you push.\n"
	if err := os.WriteFile(instrFile, []byte(instrText), 0o644); err != nil {
		t.Fatal(err)
	}
	before := dreamTree(t, repo)

	raw := []RawDreamProposal{
		dreamRaw(nil),
		dreamRaw(func(r *RawDreamProposal) { r.Scope, r.Text = "personal", "Answer in Portuguese." }),
		dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Target, r.Line, r.Text = "instruction", "AGENTS.md", "Run `make test` before you push.", "Run `go test ./...`."
		}),
		dreamRaw(func(r *RawDreamProposal) { r.Excerpts = r.Excerpts[:1] }), // dropped
	}
	got, err := IngestDream(repo, proj, cache, dreamPassOf(), dreamInstr(instrText), raw, DreamRun{}, dreamNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Received != 4 || len(got.Project) != 2 || len(got.Personal) != 1 || got.Dropped[DreamDropFewSessions] != 1 {
		t.Fatalf("ingest = %+v; want 4 received, 2 project, 1 personal, 1 dropped for too few sessions", got)
	}

	queue, _ := store.LoadDreamProposals(repo)
	if len(queue) != 2 || queue[0].N != 1 || queue[1].N != 2 || queue[0].Status != store.DreamOpen {
		t.Fatalf("backend queue = %+v; want the two project proposals, numbered 1 and 2", queue)
	}
	for _, p := range queue {
		if p.Scope != "project" || strings.Contains(p.Text, "Portuguese") {
			t.Fatalf("a personal proposal reached the backend: %+v", p)
		}
	}
	if pers, _ := store.LoadPersonalDream(cache); len(pers) != 1 || pers[0].N != 1 || pers[0].Scope != "personal" {
		t.Fatalf("personal queue = %+v; want the one personal proposal, numbered apart as 1", pers)
	}
	raws, _ := os.ReadFile(filepath.Join(repo, "dream", "proposals.json"))
	if strings.Contains(string(raws), "Portuguese") {
		t.Fatal("personal text found in the backend's queue file")
	}

	if after := dreamTree(t, repo); !reflect.DeepEqual(before, after) {
		t.Fatalf("the ingestion changed something outside dream/ and the event log")
	}
	if b, _ := os.ReadFile(instrFile); string(b) != instrText {
		t.Fatal("the ingestion changed an instruction file")
	}
	evs, _ := store.ReadEvents(repo)
	var ev *domain.Event
	for i := range evs {
		if evs[i].Type == "dream.ingested" {
			ev = &evs[i]
		}
	}
	if ev == nil {
		t.Fatal("no dream.ingested event")
	}
	for k, want := range map[string]string{"days": "7", "read": "5", "received": "4", "accepted": "2", "personal": "1", "dropped": "too-few-sessions: 1"} {
		if ev.Payload[k] != want {
			t.Errorf("event %s = %q, want %q (payload %v)", k, ev.Payload[k], want, ev.Payload)
		}
	}
}

// F-0618 crit. 5
func TestIngestDream_ATokenInATranscriptNeverReachesTheQueue(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache, root := t.TempDir(), t.TempDir()
	const token = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	for _, id := range []string{"sa", "sb", "sc"} {
		dreamTranscript(t, root, proj, "", id, time.Hour, dreamSaid("deploy with GITHUB_TOKEN="+token+" and password=hunter2 again"))
	}
	pass, err := BuildDreamPass(cache, proj, []string{root}, dreamNow, 7)
	if err != nil || len(pass.Sessions) != 3 {
		t.Fatalf("pass = %+v, %v", pass, err)
	}
	if blob, _ := json.Marshal(pass); strings.Contains(string(blob), token) || strings.Contains(string(blob), "hunter2") {
		t.Fatalf("a secret is in the digests that go to the prompt: %s", blob)
	}
	quote := func(session string) RawDreamExcerpt {
		return RawDreamExcerpt{session, "deploy with GITHUB_TOKEN=[redacted] and password=[redacted] again"}
	}
	leak := RawDreamProposal{Kind: "new", Scope: "project", Text: "Never deploy with a token on the line.", Reason: "repeated",
		Excerpts: []RawDreamExcerpt{quote("sa"), quote("sb"), {"sc", "deploy with GITHUB_TOKEN=" + token}}}
	clean := leak
	clean.Excerpts = []RawDreamExcerpt{quote("sa"), quote("sb"), quote("sc")}

	got, err := IngestDream(repo, proj, cache, pass, nil, []RawDreamProposal{leak, clean}, DreamRun{}, dreamNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Project) != 1 || got.Dropped[DreamDropExcerpt] != 1 {
		t.Fatalf("ingest = %+v; want the quote of the raw token dropped and the redacted one kept", got)
	}
	_ = filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.Contains(p, "/.git/") {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), token) || strings.Contains(string(b), "hunter2") {
				t.Errorf("a secret is in the backend file %s", p)
			}
		}
		return nil
	})
}

// F-0618 crit. 2, 15
func TestBuildDreamPrompt_HoldsDigestsFocusInstructionsScopeQuestionAndFormat(t *testing.T) {
	pass := dreamPassOf()
	instr := []lint.InstructionFile{
		{Path: "AGENTS.md", Text: "# Rules\nRun `make test` before you push.\nexport TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123456789\n"},
		{Path: "CLAUDE.md", Text: "@AGENTS.md\n"},
		{Path: "docs/AGENTS.md", Text: "", Symlink: true},
	}
	notes := []store.Note{{ID: "N-0007", Title: "Billing vocabulary", State: domain.NoteActive}, {ID: "N-0008", Title: "Old thing", State: domain.NoteSuperseded}}
	got := BuildDreamPrompt(doclang.EN, pass, instr, notes, "Only build failures matter.", ".docs/dream/.pending/proposals.json")

	for _, want := range []string{
		"s1", "s4", "always run go test, never make test (s3)", // every digest
		"Only build failures matter.",                                 // the focus
		"AGENTS.md", "Run `make test` before you push.", "@AGENTS.md", // the instruction files
		"stay true and useful to another person on another machine", // the scope question
		"at least 3 sessions", "one subagent per session",
		`"excerpts"`, `"scope"`, ".docs/dream/.pending/proposals.json",
		"N-0007  Billing vocabulary",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(got, "N-0008") {
		t.Error("a superseded note is in the catalog")
	}
	if strings.Contains(got, "ghp_abcdefghij") {
		t.Error("a secret in an instruction file went into the prompt")
	}
	if n := strings.Count(got, "Run `make test` before you push."); n != 1 {
		t.Errorf("an instruction file is in the prompt %d times, want once", n)
	}
	if strings.Contains(BuildDreamPrompt(doclang.EN, pass, nil, nil, "", "x.json"), "Focus of this project") {
		t.Error("an empty focus still prints its heading")
	}
}

// F-0618 crit. 2
func TestDreamPassSurvivesTheCache(t *testing.T) {
	cache := t.TempDir()
	pass := dreamPassOf()
	if err := SaveDreamPass(cache, pass); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDreamPass(cache)
	if err != nil || !reflect.DeepEqual(got.Sessions, pass.Sessions) || got.Read != 5 || !got.Until.Equal(pass.Until) {
		t.Fatalf("loaded = %+v, %v", got, err)
	}
	if _, err := LoadDreamPass(t.TempDir()); !errors.Is(err, ErrNoDreamPass) {
		t.Fatalf("no pass: %v, want ErrNoDreamPass", err)
	}
}

// F-0618 crit. 10
func TestDreamDue(t *testing.T) {
	ev := func(at time.Time) domain.Event { return domain.Event{Type: "dream.ingested", At: at} }
	other := domain.Event{Type: "note.created", At: dreamNow}
	day := 24 * time.Hour
	cases := []struct {
		name      string
		enabled   bool
		events    []domain.Event
		session   time.Duration // age of the newest session; 0 = no session
		want      bool
		emptyPass time.Duration // age of a pass that found nothing to read; 0 = none
	}{
		{"never run, a session", true, nil, day, true, 0},
		{"never run, no session", true, nil, 0, false, 0},
		{"off", false, nil, day, false, 0},
		{"last pass 8 days ago, a session since", true, []domain.Event{ev(dreamNow.Add(-8 * day)), other}, day, true, 0},
		{"last pass 3 days ago", true, []domain.Event{ev(dreamNow.Add(-3 * day))}, day, false, 0},
		{"last pass 8 days ago, no session since", true, []domain.Event{ev(dreamNow.Add(-8 * day))}, 9 * day, false, 0},
		{"a pass with nothing to read counts as a pass", true, nil, day, false, 2 * day},
		{"an old empty pass does not hide new sessions", true, nil, day, true, 9 * day},
		{"the newest pass counts", true, []domain.Event{ev(dreamNow.Add(-30 * day)), ev(dreamNow.Add(-2 * day))}, day, false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, projDir, cache := t.TempDir(), t.TempDir(), t.TempDir()
			if c.emptyPass > 0 {
				if err := RecordEmptyDreamPass(cache, dreamNow.Add(-c.emptyPass)); err != nil {
					t.Fatal(err)
				}
			}
			if c.session > 0 {
				dreamTranscript(t, root, projDir, "feat-x", "sess-1", c.session, `{"type":"user"}`)
				// Nothing may read a transcript to decide this.
				if err := os.Chmod(filepath.Join(root, "projects", dreamSlug(projDir)+"--claude-worktrees-feat-x", "sess-1.jsonl"), 0); err != nil {
					t.Fatal(err)
				}
			}
			if got := DreamDue(projDir, cache, c.enabled, 7, c.events, []string{root}, dreamNow); got != c.want {
				t.Fatalf("DreamDue = %v, want %v", got, c.want)
			}
		})
	}
}

// F-0618 crit. 5
func TestFilterDreamProposals_RedactsTheTextTheAgentWrote(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	const tok = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	raw := dreamRaw(func(r *RawDreamProposal) {
		r.Title, r.Text, r.Reason = "Deploy with "+tok, "Never export GITHUB_TOKEN="+tok, "seen with password=hunter2"
	})
	got, dropped, err := FilterDreamProposals(repo, dreamPassOf(), nil, []RawDreamProposal{raw})
	if err != nil || len(got) != 1 {
		t.Fatalf("kept %d, dropped %v, %v", len(got), dropped, err)
	}
	blob, _ := json.Marshal(got[0])
	if strings.Contains(string(blob), tok) || strings.Contains(string(blob), "hunter2") || !strings.Contains(got[0].Text, "[redacted]") {
		t.Fatalf("a secret of the agent's own text reached the proposal: %s", blob)
	}

	const text = "# Rules\nexport TOKEN=" + tok + "\n"
	line := dreamRaw(func(r *RawDreamProposal) {
		r.Kind, r.Target, r.Line, r.Text = "instruction", "AGENTS.md", "export TOKEN="+tok, "export TOKEN=$TOKEN"
	})
	got, dropped, err = FilterDreamProposals(repo, dreamPassOf(), dreamInstr(text), []RawDreamProposal{line})
	if err != nil || len(got) != 0 || dropped[DreamDropLineSecret] != 1 {
		t.Fatalf("kept %d, dropped %v; want the quoted line that holds a secret refused as %s", len(got), dropped, DreamDropLineSecret)
	}
}

// F-0618 crit. 3: every session the count names shows its excerpt.
func TestFilterDreamProposals_KeepsAnExcerptForEachSessionCounted(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	raw := dreamRaw(func(r *RawDreamProposal) {
		r.Excerpts = append(r.Excerpts, RawDreamExcerpt{"s4", "always run go test, never make test (s4)"})
	})
	got, _, err := FilterDreamProposals(repo, dreamPassOf(), nil, []RawDreamProposal{raw})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Count != 4 || len(got[0].Excerpts) != 4 {
		t.Fatalf("kept = %+v; want one proposal counting 4 sessions with 4 excerpts", got)
	}
	var shown []string
	for _, e := range got[0].Excerpts {
		shown = append(shown, e.Session)
	}
	slices.Sort(shown)
	if !reflect.DeepEqual(shown, got[0].Sessions) {
		t.Fatalf("excerpts of %v, sessions counted %v: want one excerpt per session counted", shown, got[0].Sessions)
	}
}

// F-0618 crit. 16: what the pass saw and did not propose comes back with its
// reason, redacted and capped, and none of it reaches a queue.
func TestIngestDream_ListsWhatWasLeftOutAndQueuesNoneOfIt(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	cache := t.TempDir()
	token := "ghp_" + "Qm7Rx2KpL9vT4nW8yZ1aB3cD5eF6gH7iJ0kL"
	raw := []RawDreamProposal{
		dreamRaw(nil),
		{Kind: "left_out", Text: "asked once to rename the --port flag, token " + token, Reason: "seen in 1 session (s2)"},
		{Kind: "left_out", Text: "  ", Reason: "empty: ignored"},
		{Kind: " Left_Out ", Text: "asked once for a dark theme", Reason: "seen in 1 session"},
	}
	for i := range dreamLeftOutMax + 1 {
		raw = append(raw, RawDreamProposal{Kind: "left_out", Text: fmt.Sprintf("one-off %d", i), Reason: "a single request"})
	}
	got, err := IngestDream(repo, proj, cache, dreamPassOf(), nil, raw, DreamRun{}, dreamNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Received != 1 || len(got.Project) != 1 || len(got.Dropped) != 0 {
		t.Fatalf("ingest = %+v; want 1 proposal received and queued, nothing dropped (a left-out item is not a proposal)", got)
	}
	if got.LeftOutTotal != dreamLeftOutMax+3 || len(got.LeftOut) != dreamLeftOutMax {
		t.Fatalf("left out: %d listed of %d; want %d of %d (the kind read in any case)", len(got.LeftOut), got.LeftOutTotal, dreamLeftOutMax, dreamLeftOutMax+3)
	}
	first := got.LeftOut[0]
	if !strings.HasPrefix(first.Text, "asked once to rename the --port flag") || first.Reason != "seen in 1 session (s2)" || strings.Contains(first.Text, token) {
		t.Fatalf("first left out = %+v; want the item with its reason and the token redacted", first)
	}
	if queue, _ := store.LoadDreamProposals(repo); len(queue) != 1 {
		t.Fatalf("queue holds %d proposals, want 1", len(queue))
	}
	evs, _ := store.ReadEvents(repo)
	if ev := evs[len(evs)-1]; ev.Type != "dream.ingested" || ev.Payload["left_out"] != strconv.Itoa(dreamLeftOutMax+3) || ev.Payload["received"] != "1" {
		t.Fatalf("event = %s %v; want dream.ingested counting %d left out and 1 received", ev.Type, ev.Payload, dreamLeftOutMax+3)
	}
}

// F-0618 crit. 16: the prompt asks for every pattern seen, of both scopes,
// to end in the answer, as a proposal or as left_out with the reason; and for
// one excerpt per session, all of them shown.
func TestBuildDreamPrompt_AsksForEveryPatternSeenAndWhatWasLeftOut(t *testing.T) {
	got := BuildDreamPrompt(doclang.EN, dreamPassOf(), nil, nil, "", "answer.json")
	for _, want := range []string{`"kind": "left_out"`, "Every pattern you saw", "both scopes", "shown to the person"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(got, "keeps the first 3") {
		t.Error("prompt still says only the first 3 excerpts are kept")
	}
	if strings.Contains(got, "An empty array [] is a fine answer") {
		t.Error("prompt still calls an empty answer fine, against listing what was left out")
	}
}
