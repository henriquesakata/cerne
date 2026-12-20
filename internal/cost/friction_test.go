package cost

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// interruptLine is a user line the harness writes when the person interrupts.
func interruptLine(min int, text string) string {
	return userLine("s", at(min), []any{map[string]any{"type": "text", "text": text}}, nil)
}

// TestReadSessionMarksInterruptionsAndCompactions (F-0687 crit. 1, 2): a
// typed message is a human prompt; the harness's own message, an interruption
// (either text) and a compact summary are not; the summary becomes a tick of
// its own and the interruption a prompt flagged as such, without any text.
func TestReadSessionMarksInterruptionsAndCompactions(t *testing.T) { // F-0687 crit. 1, 2
	root := t.TempDir()
	p := writeLines(t, root, "-tmp-p/s.jsonl",
		userLine("s", at(1), "typed by the person", nil),
		userLine("s", at(2), "a task notification", map[string]any{"isMeta": true}),
		userLine("s", at(3), "another session says", map[string]any{"promptSource": "system"}),
		interruptLine(4, interruptedByUser),
		interruptLine(5, interruptedForToolUse),
		userLine("s", at(6), "SUMMARY-TEXT", map[string]any{"isCompactSummary": true}),
		userLine("s", at(7), "typed again", nil),
	)
	_, ticks, err := readSession("s", []tfile{{rel: "-tmp-p/s.jsonl", abs: p}})
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		typ              tickType
		human, interrupt bool
	}
	var got, want []row
	for _, k := range ticks {
		got = append(got, row{k.typ, k.human, k.interrupt})
	}
	want = []row{
		{tickPrompt, true, false},
		{tickPrompt, false, false},
		{tickPrompt, false, false},
		{tickPrompt, false, true},
		{tickPrompt, false, true},
		{tickCompact, false, false},
		{tickPrompt, true, false},
	}
	if len(got) != len(want) {
		t.Fatalf("ticks = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tick %d = %v, want %v", i, got[i], want[i])
		}
	}
}

// TestCompactionTickLeavesTheTimingAlone (F-0687 crit. 2): a compact summary
// is not a timed line — the pause around it measures as if it were absent.
func TestCompactionTickLeavesTheTimingAlone(t *testing.T) { // F-0687 crit. 2
	lines := []string{
		userLine("s", at(0), "go", nil),
		asst(at(1), "m1"),
		userLine("s", at(10), "again", nil), // 9 mn of wait
		asst(at(11), "m2"),
	}
	with := append(slices.Clone(lines[:2]), userLine("s", at(5), "SUMMARY", map[string]any{"isCompactSummary": true}), lines[2], lines[3])
	a := timingOf(t, timingFixture(t, lines...), "F-0001")
	b := timingOf(t, timingFixture(t, with...), "F-0001")
	if a.HumanWaitSeconds != 9*mn || b.HumanWaitSeconds != a.HumanWaitSeconds || b.ActiveSeconds != a.ActiveSeconds {
		t.Fatalf("wait %d active %d with a compaction, want %d and %d", b.HumanWaitSeconds, b.ActiveSeconds, a.HumanWaitSeconds, a.ActiveSeconds)
	}
}

// frictionOf computes the friction of id for sessions bound to it from at(-5).
func frictionOf(t *testing.T, in Inputs, id string) *Friction {
	t.Helper()
	r := compute(t, in, "")
	s := r.perEntity[id]
	if s == nil || s.Friction == nil {
		t.Fatalf("no friction for %s: %+v", id, s)
	}
	return s.Friction
}

func readCall(id, path string) ttool {
	return ttool{id: id, name: "Read", input: map[string]any{"file_path": path}}
}

func readMsg(min int, id, cwd string, calls ...ttool) string {
	return tmsg{ts: at(min), id: id, req: "r" + id, c: cc(1, 0, 0, 0), tools: calls, cwd: cwd}.line("s")
}

// TestFrictionCountsTheSession (F-0687 crit. 1, 2, 3): typed messages, the
// interruptions, the compactions and the reads, with a repeat of a path in
// the same session counted as a re-read; harness messages count for none.
func TestFrictionCountsTheSession(t *testing.T) { // F-0687 crit. 1, 2, 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", "/w/p", readCall("t1", "/w/p/a.go"), readCall("t2", "/w/p/b.go")),
		userLine("s", at(2), "notice", map[string]any{"isMeta": true}),
		readMsg(3, "m2", "/w/p", readCall("t3", "/w/p/a.go")),
		interruptLine(4, interruptedForToolUse),
		userLine("s", at(5), "SUMMARY", map[string]any{"isCompactSummary": true}),
		userLine("s", at(6), "again", nil),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	got := frictionOf(t, in, "F-0001")
	want := &Friction{Prompts: 2, Interrupts: 1, Compactions: 1, Reads: 3, DistinctFiles: 2, Rereads: 1, TopRereads: []PathCount{{"a.go", 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("friction = %+v, want %+v", got, want)
	}
}

// TestRereadIsPerSession (F-0687 crit. 3): the same file read once in each of
// two sessions is not a re-read — a compaction or a new session makes reading
// again legitimate.
func TestRereadIsPerSession(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	for _, s := range []string{"s", "s2"} {
		writeLines(t, in.Roots[0], "-tmp-p/"+s+".jsonl",
			userLine(s, at(0), "go", nil),
			tmsg{ts: at(1), id: "m" + s, req: "r" + s, c: cc(1, 0, 0, 0), tools: []ttool{readCall("t"+s, "/w/p/a.go")}, cwd: "/w/p"}.line(s))
		turnBind(t, in.CacheDir, s, "F-0001", at(-5), false)
	}
	got := frictionOf(t, in, "F-0001")
	if got.Reads != 2 || got.DistinctFiles != 2 || got.Rereads != 0 || len(got.TopRereads) != 0 {
		t.Fatalf("friction = %+v, want 2 reads, 2 distinct, 0 re-reads", got)
	}
}

// TestFrictionFollowsTheBindingInForce (F-0687 crit. 1, 3): the entity bound
// at the line gets the message and the read; a re-read after a switch counts
// for the new entity, which opened the file again.
func TestFrictionFollowsTheBindingInForce(t *testing.T) { // F-0687 crit. 1, 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	saveFeature(t, in.RepoDir, "F-0002", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", "/w/p", readCall("t1", "/w/p/a.go")),
		userLine("s", at(11), "now the other", nil),
		readMsg(12, "m2", "/w/p", readCall("t2", "/w/p/a.go")),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	turnBind(t, in.CacheDir, "s", "F-0002", at(10), false)
	one, two := frictionOf(t, in, "F-0001"), frictionOf(t, in, "F-0002")
	if one.Prompts != 1 || one.Reads != 1 || one.Rereads != 0 {
		t.Fatalf("F-0001 = %+v", one)
	}
	if two.Prompts != 1 || two.Reads != 1 || two.Rereads != 1 {
		t.Fatalf("F-0002 = %+v", two)
	}
}

// TestFrictionNotMeasuredIsNotZero (F-0687 crit. 6): a file share from before
// (no friction) folds to none; one measured with nothing to count is a zero.
func TestFrictionNotMeasuredIsNotZero(t *testing.T) { // F-0687 crit. 6
	var old fileAgg
	if err := json.Unmarshal([]byte(`{"messages":1,"buckets":[],"timed":true,"tooled":true}`), &old); err != nil {
		t.Fatal(err)
	}
	k := aggKey{"F-0001", "s", "-tmp-p/s.jsonl"}
	if s := shares(map[aggKey]*fileAgg{k: &old})["F-0001"]; s.Friction != nil {
		t.Fatalf("old snapshot: Friction = %+v, want nil (not measured)", s.Friction)
	}
	if s := shares(map[aggKey]*fileAgg{k: {Messages: 1, Friction: &fileFriction{}}})["F-0001"]; s.Friction == nil || !reflect.DeepEqual(*s.Friction, Friction{}) {
		t.Fatalf("measured with nothing: Friction = %+v, want a zero", s.Friction)
	}
}

// TestRereadPathsStayInsideTheProject (F-0687 crit. 3, 7): the anchor names at
// most 5 re-read paths, relative to the project; a path outside it —
// /etc/hosts, a home path, another repository — counts in the numbers and
// never by name; a worktree's own prefix is dropped.
func TestRereadPathsStayInsideTheProject(t *testing.T) { // F-0687 crit. 3, 7
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	paths := []string{
		"/w/p/a.go", "/etc/hosts", "~/.ssh/id_ed25519", "/w/other/x.go", "/w/p/.claude/worktrees/wt/b.go",
		"/w/p/c.go", "/w/p/d.go", "/w/p/e.go", "/w/p/f.go", "/w/p/g.go",
	}
	var lines []string
	lines = append(lines, userLine("s", at(0), "go", nil))
	n := 0
	for pass := 0; pass < 2; pass++ { // each path twice: the second read is the re-read
		for _, p := range paths {
			n++
			lines = append(lines, readMsg(n, "m"+strconv.Itoa(n), "/w/p", readCall("t"+strconv.Itoa(n), p)))
		}
	}
	// a.go is read a third time: it leads the list
	lines = append(lines, readMsg(n+1, "mx", "/w/p", readCall("tx", "/w/p/a.go")))
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl", lines...)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	got := frictionOf(t, in, "F-0001")
	if got.Reads != 21 || got.Rereads != 11 {
		t.Fatalf("numbers = %+v, want 21 reads and 11 re-reads (outside paths included)", got)
	}
	want := []PathCount{{"a.go", 2}, {"b.go", 1}, {"c.go", 1}, {"d.go", 1}, {"e.go", 1}}
	if !reflect.DeepEqual(got.TopRereads, want) {
		t.Fatalf("top re-reads = %v, want %v", got.TopRereads, want)
	}
}

// TestStampCarriesFrictionWithoutContent (F-0687 crit. 7, 8): the v1 anchor
// and `cost --json` hold the same measure; a marker in the person's message,
// in a read's content and in the compact summary is in neither; an anchor from
// before reads as not measured.
func TestStampCarriesFrictionWithoutContent(t *testing.T) { // F-0687 crit. 7, 8
	const marker = "SEGREDO-F0687"
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "please "+marker, nil),
		readMsg(1, "m1", "/w/p", readCall("t1", "/w/p/a.go"), readCall("t2", "/w/p/a.go")),
		toolResultLine(2, "t1", false, "file says "+marker),
		userLine("s", at(3), marker+" summary", map[string]any{"isCompactSummary": true}),
		interruptLine(4, interruptedByUser),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	r := compute(t, in, "F-0001")
	want := &Friction{Prompts: 1, Interrupts: 1, Compactions: 1, Reads: 2, DistinctFiles: 1, Rereads: 1, TopRereads: []PathCount{{"a.go", 1}}}
	if !reflect.DeepEqual(r.Friction, want) {
		t.Fatalf("Report.Friction = %+v, want %+v", r.Friction, want)
	}
	doc := mustStamp(t, resultDoc("F-0001"), r)
	raw, _ := json.Marshal(r)
	if strings.Contains(doc, marker) || strings.Contains(string(raw), marker) {
		t.Fatalf("the marker leaked into the anchor or the JSON:\n%s\n%s", doc, raw)
	}
	a, ok := anchor(doc)
	if !ok || !reflect.DeepEqual(a.Friction, r.Friction) {
		t.Fatalf("anchor friction = %+v, want %+v", a.Friction, r.Friction)
	}
	if !strings.Contains(string(raw), `"friction":{"prompts":1,`) {
		t.Fatalf("cost --json lacks friction: %s", raw)
	}
	old, ok := anchor(mustStamp(t, resultDoc("F-0002"), stampReport("F-0002", cc(1, 0, 0, 0), 1)))
	if !ok || old.Friction != nil {
		t.Fatalf("an anchor without friction reads as %+v, want nil", old.Friction)
	}
}

// TestRelPathRootsAtTheProjectNotTheWorktree (F-0687 crit. 3, 7): a session
// that ran in a worktree under the project names its files the same as one at
// the project root, whether it read the worktree's copy or the main checkout's.
func TestRelPathRootsAtTheProjectNotTheWorktree(t *testing.T) { // F-0687 crit. 3, 7
	wt := "/w/p/.claude/worktrees/wt"
	for _, c := range []struct{ path, cwd, want string }{
		{"/w/p/internal/a.go", wt, "internal/a.go"},
		{wt + "/internal/a.go", wt, "internal/a.go"},
		{wt + "/sub/internal/a.go", wt + "/sub", "sub/internal/a.go"},
		{"/w/p/internal/a.go", "/w/p", "internal/a.go"},
		{"/etc/hosts", wt, ""},
		{"~/.ssh/id_rsa", wt, ""},
		{"/w/other/a.go", wt, ""},
		{"/w/p", wt, "."},
	} {
		if got := relPath(c.path, c.cwd); got != c.want {
			t.Errorf("relPath(%q, %q) = %q, want %q", c.path, c.cwd, got, c.want)
		}
	}
}
