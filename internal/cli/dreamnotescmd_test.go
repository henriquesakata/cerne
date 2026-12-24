package cli

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamNotesProject is dreamPassProject under git, with a versioned a.go and
// one note per body: N-0001, N-0002…, each of a component of its own.
func dreamNotesProject(t *testing.T, mode string, bodies ...string) (projDir, repoDir string) {
	t.Helper()
	projDir, repoDir = dreamPassProject(t, mode)
	if err := os.WriteFile(filepath.Join(projDir, "a.go"), []byte("// N-0001\nfunc Retry() { backoff(3) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "a.go"}} {
		if out, err := exec.Command("git", append([]string{"-C", projDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	titles := []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo"}
	for i, body := range bodies {
		if _, err := app.CreateNote(repoDir, projDir, titles[i], body, nil, nil, []string{"part" + titles[i]}, []string{"edit:" + titles[i] + "/**"}, "", nil, true, false); err != nil {
			t.Fatal(err)
		}
	}
	return projDir, repoDir
}

func writeDreamNotesAnswer(t *testing.T, projDir, part, answer string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(projDir, ".docs", "dream", ".pending", "notes-"+part+".json"), []byte(answer), 0o644); err != nil {
		t.Fatal(err)
	}
}

const retireAlpha = `{"kind":"retire","target":"N-0001","why":"in-code","proof":[{"file":"a.go","text":"func Retry() { backoff(3) }"}],"reason":"a.go shows it"}`

// F-0724 crit. 1, 2: the command writes the request in parts with no session
// read, clears only what an earlier review left, and the ingestion says which
// part has no answer. A CLI agent's mode, the detected default, is no obstacle.
func TestDreamNotes_WritesThePartsAndIngestsTheAnswers(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "claude-cli", "Retry backs off. "+strings.Repeat("a ", 40_000), strings.Repeat("b ", 40_000))
	if _, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir); !errors.Is(err, app.ErrNoDreamPass) {
		t.Fatalf("ingest before a pass: %v, want ErrNoDreamPass", err)
	}
	pending := filepath.Join(projDir, ".docs", "dream", ".pending")
	if err := os.MkdirAll(pending, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"notes-1.json", "notes-7.md", "prompt.md", "proposals.json"} {
		if err := os.WriteFile(filepath.Join(pending, f), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := execCerne(t, "dream", "--notes", "--dir", projDir)
	if err != nil || !strings.Contains(out, "2 active note(s) in 2 part(s)") || !strings.Contains(out, ".docs/dream/.pending/notes-1.md") || !strings.Contains(out, "cerne dream --notes --ingest") {
		t.Fatalf("dream --notes: %v\n%s", err, out)
	}
	all := ""
	for _, f := range []string{"notes-1.md", "notes-2.md"} {
		data, err := os.ReadFile(filepath.Join(pending, f))
		if err != nil {
			t.Fatal(err)
		}
		all += string(data)
	}
	if strings.Contains(all, "sess-a") || strings.Contains(all, "always run go test") {
		t.Error("the pass over the notes read the sessions")
	}
	if !strings.Contains(all, "Only build failures matter.") || !strings.Contains(all, ".docs/dream/.pending/notes-2.json") {
		t.Error("the request lacks the focus or where to answer")
	}
	for f, there := range map[string]bool{"notes-1.json": false, "notes-7.md": false, "prompt.md": true, "proposals.json": true} {
		if _, err := os.Stat(filepath.Join(pending, f)); (err == nil) != there {
			t.Errorf("%s exists = %v, want %v", f, err == nil, there)
		}
	}

	if out, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir); err == nil {
		t.Fatalf("ingest with no answer at all: no error\n%s", out)
	}
	part := "1"
	if data, _ := os.ReadFile(filepath.Join(pending, "notes-2.md")); strings.Contains(string(data), "=== Note N-0001 ===") {
		part = "2"
	}
	writeDreamNotesAnswer(t, projDir, part, "```json\n["+retireAlpha+`,{"kind":"retire","target":"N-0002","why":"in-code","reason":"no proof"},{"kind":"left_out","text":"N-0002: b","reason":"it stays"}]`+"\n```")
	out, err = execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir)
	if err != nil {
		t.Fatalf("ingest: %v\n%s", err, out)
	}
	for _, want := range []string{"Queued 1 proposal(s) from 2 received, over 1 of 2 part(s)", "no-proof: N-0002", "No answer for: .docs/dream/.pending/notes-", "cerne dream pending", "- N-0002: b: it stays"} {
		if !strings.Contains(out, want) {
			t.Errorf("ingest lacks %q:\n%s", want, out)
		}
	}
	writeDreamNotesAnswer(t, projDir, map[string]string{"1": "2", "2": "1"}[part], "not an answer")
	out, err = execCerne(t, "dream", "--notes", "--ingest", "--dir", projDir)
	if err != nil || !strings.Contains(out, "Unreadable answer") || !strings.Contains(out, "already-proposed: N-0001") {
		t.Errorf("ingest with an unreadable part: %v\n%s", err, out)
	}
	if q, _ := store.LoadDreamProposals(repoDir); len(q) != 1 {
		t.Errorf("queue = %+v, want one proposal", q)
	}
}

// F-0724 crit. 1, 10: two worktrees of the project review the notes at once: each
// answer is checked against what its own request showed, not the last one's.
func TestDreamNotes_EachWorktreeHasItsOwnPass(t *testing.T) {
	a, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.")
	b := t.TempDir()
	for _, f := range []string{".cernerc", "docs.lock", "a.go"} {
		data, err := os.ReadFile(filepath.Join(a, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(b, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "a.go"}} {
		if out, err := exec.Command("git", append([]string{"-C", b}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if out, err := execCerne(t, "dream", "--notes", "--dir", a); err != nil {
		t.Fatalf("in a: %v\n%s", err, out)
	}
	if _, err := app.AddErrata(repoDir, a, "N-0001", "it changed", "human"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--notes", "--dir", b); err != nil {
		t.Fatalf("in b: %v\n%s", err, out)
	}
	for dir, want := range map[string]string{a: "note-changed-after-the-pass: N-0001", b: "Queued 1 proposal(s)"} {
		writeDreamNotesAnswer(t, dir, "1", "["+retireAlpha+"]")
		if out, err := execCerne(t, "dream", "--notes", "--ingest", "--dir", dir); err != nil || !strings.Contains(out, want) {
			t.Errorf("ingest lacks %q: %v\n%s", want, err, out)
		}
	}
}

// F-0724 crit. 12: the switch is dream.enabled; a mode that sends the request
// to a model through an API is refused with how to run it, and so are the flags
// of the pass over the sessions.
func TestDreamNotes_Refusals(t *testing.T) {
	projDir, _ := dreamNotesProject(t, "byo-key", "Alpha body.")
	_, err := execCerne(t, "dream", "--notes", "--dir", projDir)
	if !errors.Is(err, errDreamNotesMode) || !strings.Contains(err.Error(), "'cerne settings set llm.mode delegation --scope project'") {
		t.Fatalf("with an API mode: %v; want the refusal with how to run it", err)
	}
	runQuotedCommands(t, err.Error(), projDir) // it turns the mode to delegation
	for _, args := range [][]string{{"--days", "3"}, {"--cards-since", "2026-12-01"}, {"--ingest", "--from", "-"}, {"--yes"}} {
		if _, err := execCerne(t, append([]string{"dream", "--notes", "--dir", projDir}, args...)...); err == nil || !strings.Contains(err.Error(), "none of the others can be") {
			t.Errorf("--notes with %v: %v, want it refused", args, err)
		}
	}
	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"--ingest"}} {
		if _, err := execCerne(t, append([]string{"dream", "--notes", "--dir", projDir}, args...)...); !errors.Is(err, errDreamOff) {
			t.Errorf("--notes %v with the switch off: %v, want errDreamOff", args, err)
		}
	}
}

// dreamNotesQueue queues, for the notes of dreamNotesProject, a retirement of
// N-0001 (#1), a shortening of N-0002 (#2), a retirement of N-0003 (#3) and one
// of the sessions (#4); then N-0003 changes, so #3 is stale.
func dreamNotesQueue(t *testing.T, projDir, repoDir string) {
	t.Helper()
	of := func(n int, kind, target string) store.DreamProposal {
		h, err := store.ReviewContentHash(repoDir, "note", target)
		if err != nil {
			t.Fatal(err)
		}
		return store.DreamProposal{N: n, Kind: kind, Target: target, Scope: "project", Reason: "because " + target, Status: store.DreamOpen, From: store.DreamFromNotes,
			NoteHashes: map[string]string{target: h}, Sessions: []string{}, Excerpts: []store.DreamExcerpt{}}
	}
	one, two, three := of(1, "retire", "N-0001"), of(2, "supersede", "N-0002"), of(3, "retire", "N-0003")
	one.Why, one.Proof = "in-code", []store.DreamProof{{File: "a.go", Text: "func Retry() { backoff(3) }"}}
	two.Text, two.Gist, two.Removed = "Short bravo.", "Do bravo.", []string{"the history of bravo"}
	three.Why, three.Proof = "duplicate", []store.DreamProof{{Note: "N-0001"}}
	four := store.DreamProposal{N: 4, Kind: "new", Scope: "project", Title: "From the sessions", Text: "Said three times.", Count: 3, Sessions: []string{"s1", "s2", "s3"}, Status: store.DreamOpen}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{one, two, three, four})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AddErrata(repoDir, projDir, "N-0003", "it changed", "human"); err != nil {
		t.Fatal(err)
	}
}

// F-0724 crit. 8, 10: pending opens with the sums and shows each proposal of
// the notes with its reason, evidence, what left, use, citations, before and
// after; the stale one closes the list, marked. next does not count it.
func TestDreamPending_ShowsWhatANotesProposalWouldDo(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body, seen in a.go.", "Bravo body, long and with its history.", "Charlie body.", "Delta cites N-0001.")
	dreamNotesQueue(t, projDir, repoDir)
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	if !strings.HasPrefix(out, "Review of the notes: 2 note(s) would leave and 1 would enter; their text goes from ") || !strings.Contains(strings.SplitN(out, "\n", 2)[0], " to 12 characters") {
		t.Errorf("pending does not open with the sums:\n%s", out)
	}
	for _, want := range []string{"#1  retire  N-0001  Alpha", "why: in-code: because N-0001", "proof: a.go: \"func Retry() { backoff(3) }\"", "use: not measured on this machine",
		"files that cite it: a.go", "documents that cite it: N-0004", "Alpha body, seen in a.go.", "after: the note leaves",
		"#2  supersede  N-0002  Bravo", "gist: Do bravo.", "left out: the history of bravo", "Bravo body, long and with its history.", "Short bravo.",
		"#4  new  3 sessions  Said three times.", "#3  retire  N-0003  Charlie  stale: N-0003 changed after the pass"} {
		if !strings.Contains(out, want) {
			t.Errorf("pending lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "#3 ") < strings.Index(out, "#4 ") {
		t.Errorf("the stale proposal is not last:\n%s", out)
	}
	app.RecordNoteDeliveries(filepath.Dir(repoDir), time.Now(), app.DeliveryEdit, "x", "s1", []string{"N-0001"})
	if out, _ := execCerne(t, "dream", "pending", "--dir", projDir); !strings.Contains(out, "use: N-0001 1 deliveries, 0 uses") {
		t.Errorf("pending lacks the use:\n%s", out)
	}
	js, err := execCerne(t, "dream", "pending", "--json", "--dir", projDir)
	var list []app.DreamView
	if err != nil || json.Unmarshal([]byte(js), &list) != nil || len(list) != 4 || !list[3].Stale() || list[0].CitedDocs[0] != "N-0004" {
		t.Errorf("pending --json: %v\n%s", err, js)
	}
	if out, err := execCerne(t, "next", "--dir", projDir); err != nil || !strings.Contains(out, "DREAM PROPOSALS (3)") {
		t.Errorf("next counts the stale one: %v\n%s", err, out)
	}
}

// B-0166: a proposal of the sessions whose note left is marked stale in pending.
func TestDreamPending_MarksAStaleProposalOfTheSessions(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.")
	p := store.DreamProposal{N: 1, Kind: "retire", Target: "N-0001", Scope: "project", Text: "Not true any more.", Count: 3, Sessions: []string{"s1", "s2", "s3"}, Status: store.DreamOpen}
	if err := app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{p})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.TransitionNote(repoDir, projDir, "N-0001", "", "gone"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "pending", "--dir", projDir); err != nil || !strings.Contains(out, "#1  retire  N-0001  Alpha  stale: N-0001 is no longer active") {
		t.Errorf("pending: %v\n%s", err, out)
	}
}

// F-0724 crit. 8: the terminal says what only the repeated note had.
func TestPrintDreamNote_WhatIsLost(t *testing.T) {
	v := app.DreamView{DreamProposal: store.DreamProposal{N: 1, Kind: "retire", Target: "N-0002", Why: "duplicate", Proof: []store.DreamProof{{Note: "N-0001"}}, From: store.DreamFromNotes},
		Lost: &app.DreamLost{When: []string{"edit:a/**", "bash:make"}, Links: []string{"F-0001"}}}
	var b strings.Builder
	printDreamNote(&b, v)
	if want := "lost with it: triggers edit:a/**, bash:make; links F-0001 (N-0001 stays as it is, without them)\n"; !strings.Contains(b.String(), want) {
		t.Errorf("lacks %q:\n%s", want, b.String())
	}
	v.Lost = nil
	b.Reset()
	if printDreamNote(&b, v); strings.Contains(b.String(), "lost with it") {
		t.Errorf("says something is lost:\n%s", b.String())
	}
}

// F-0724 crit. 8: a long list of files is cut, with the count and where the rest is.
func TestPrintDreamNote_ManyFiles(t *testing.T) {
	files := []string{"f1", "f2", "f3", "f4", "f5", "f6", "f7"}
	for n, want := range map[int]string{
		5: "files that cite it: f1, f2, f3, f4, f5\n",
		7: "files that cite it (7): f1, f2, f3, f4, f5 and 2 more: 'cerne dream pending --json' lists all\n",
	} {
		var b strings.Builder
		printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 1, Kind: "retire", Target: "N-0002", From: store.DreamFromNotes}, CitedFiles: files[:n]})
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q:\n%s", want, b.String())
		}
	}
}

// F-0724 crit. 12: an agent accepts none of the numbers it lists, and nothing is written.
func TestDreamAccept_SeveralIsHumanToo(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.", "Charlie body.")
	dreamNotesQueue(t, projDir, repoDir)
	head, _ := gitback.HeadSHA(repoDir)
	t.Setenv("CERNE_ACTOR", "agent")
	if _, err := execCerne(t, "dream", "accept", "1", "2", "4", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
		t.Errorf("as an agent: %v, want ErrHumanGate", err)
	}
	t.Setenv("CERNE_ACTOR", "human")
	if _, err := execCerne(t, "dream", "accept", "1", "x", "--dir", projDir); err == nil {
		t.Error("accept 1 x: no error")
	}
	if now, _ := gitback.HeadSHA(repoDir); now != head {
		t.Errorf("a refused accept wrote %s", now)
	}
}

// F-0724 crit. 9, 10: several at once: each in its own turn, a number given
// twice counts once, the stale one in the middle is said and does not stop the
// others, and the command ends in error.
func TestDreamAccept_SeveralAtOnce(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.", "Charlie body.")
	dreamNotesQueue(t, projDir, repoDir)
	out, err := execCerne(t, "dream", "accept", "1", "3", "#1", "2", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "1 of 3 proposals") || !errors.Is(err, app.ErrDreamStale) {
		t.Errorf("err = %v; want 1 of 3 refused, and the stale one among the causes", err)
	}
	for _, want := range []string{"#1 accepted: retired N-0001", "#3 not accepted: stale dream proposal: N-0003 changed after the pass", "#2 accepted: replaced by N-0004"} {
		if !strings.Contains(out, want) {
			t.Errorf("accept lacks %q:\n%s", want, out)
		}
	}
	if n, _ := store.LoadNote(repoDir, "N-0004"); n.Gist != "Do bravo." || len(n.When) != 1 || n.When[0] != "edit:Bravo/**" || len(n.Components) != 1 {
		t.Errorf("the new note = %+v; want the gist and what the old one had", n)
	}
	if n, _ := store.LoadNote(repoDir, "N-0003"); n.State != "active" {
		t.Errorf("N-0003 is %s", n.State)
	}
	if out, err := execCerne(t, "dream", "accept", "4", "--dir", projDir); err != nil || !strings.Contains(out, "#4 accepted: created N-0005") {
		t.Errorf("accept 4: %v\n%s", err, out)
	}
}

// F-0730 crit. 4, 5, 6: pending says what the cards answered about each note a
// proposal changes, --json carries it, and an unreadable log is said.
func TestDreamPending_ShowsWhatTheCardsAnswered(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Alpha body.", "Bravo body.", "Charlie body.")
	dreamNotesQueue(t, projDir, repoDir)
	ev := domain.NewEvent("F-0001", "feature.note_feedback", map[string]string{"helped": "", "noise": "N-0001,N-0003", "contexts": `{"N-0001":["link"],"N-0003":["link"]}`}, "human")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil || !strings.Contains(out, "    cards: N-0001 helped on 0, noise on 1 (F-0001). By context: link: helped 0, noise 1\n") {
		t.Fatalf("pending: %v\n%s", err, out)
	}
	// N-0002 has no answer, N-0003 is stale: one line in all
	if n := strings.Count(out, "    cards: "); n != 1 {
		t.Errorf("%d cards lines, want 1:\n%s", n, out)
	}
	js, err := execCerne(t, "dream", "pending", "--json", "--dir", projDir)
	for _, want := range []string{`"helped": 0`, `"noise": 1`, `"noise": 0`, `"feedback": [`, `"context": "link"`} {
		if err != nil || !strings.Contains(js, want) {
			t.Errorf("--json lacks %q: %v\n%s", want, err, js)
		}
	}
	if err := os.WriteFile(filepath.Join(repoDir, "events", "torn.ndjson"), []byte(`{"type":"feature.note_feedback","ent`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = execCerne(t, "dream", "pending", "--dir", projDir)
	if err != nil || strings.Count(out, "    cards: not read (the event log did not open)\n") != 2 || strings.Count(out, "    cards: ") != 2 {
		t.Errorf("unread: %v\n%s", err, out)
	}
}

// F-0734 crit. 6, 7
func TestPrintDreamNote_Runbook(t *testing.T) {
	p := store.DreamProposal{N: 1, Kind: "runbook", Title: "Cut a release", Target: "N-0002", From: store.DreamFromNotes, Why: "mixed", Reason: "steps", Text: "## Procedure\nS1. go", Keeps: "Only the owner tags.", Gist: "Ask the owner."}
	var b strings.Builder
	printDreamNote(&b, app.DreamView{DreamProposal: p, Current: "the old note", CitedFiles: []string{"a.go"}})
	for _, w := range []string{"splits into a note and a runbook", "files that cite it: a.go", "the old note", "| Only the owner tags.", "| S1. go", "gist: Ask the owner."} {
		if !strings.Contains(b.String(), w) {
			t.Errorf("mixed lacks %q:\n%s", w, b.String())
		}
	}
	p.Keeps, p.Why = "", "procedure"
	b.Reset()
	printDreamNote(&b, app.DreamView{DreamProposal: p, NoteTriggers: []string{"bash:git tag"}})
	for _, w := range []string{"becomes a runbook", "stops showing up", "bash:git tag", "the note leaves"} {
		if !strings.Contains(b.String(), w) {
			t.Errorf("whole lacks %q:\n%s", w, b.String())
		}
	}
	b.Reset()
	printDreamNote(&b, app.DreamView{DreamProposal: store.DreamProposal{N: 2, Kind: "errata", Target: "RB-0001", From: store.DreamFromNotes, Text: "One more step."}, Current: "the runbook", SourceNote: "N-0007"})
	if got := b.String(); !strings.Contains(got, "from note: N-0007") || !strings.Contains(got, "| One more step.") || strings.Contains(got, "cite") || strings.Contains(got, "use:") || strings.Contains(got, "left out") {
		t.Errorf("errata:\n%s", got)
	}
}

// F-0734 crit. 5
func TestPrintDreamAccepted_Runbook(t *testing.T) {
	p := store.DreamProposal{N: 1, Kind: "runbook", Target: "N-0002"}
	for _, c := range []struct{ note, want string }{
		{"", "#1 accepted: created the runbook RB-0003; N-0002 left and points at it\n"},
		{"N-0009", "#1 accepted: created the runbook RB-0003; N-0002 shortened into N-0009\n"},
	} {
		var b strings.Builder
		printDreamAccepted(&b, app.DreamAccepted{Proposal: p, ID: "RB-0003", Note: c.note})
		if b.String() != c.want {
			t.Errorf("got %q, want %q", b.String(), c.want)
		}
	}
	var b strings.Builder
	p.Target = ""
	printDreamAccepted(&b, app.DreamAccepted{Proposal: p, ID: "RB-0003"})
	if b.String() != "#1 accepted: created the runbook RB-0003\n" {
		t.Errorf("sessions: %q", b.String())
	}
}
