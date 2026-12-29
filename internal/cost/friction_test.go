package cost

import (
	"crypto/sha256"
	"encoding/hex"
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
		{tickPrompt, true, true}, // human is unchanged: the per-turn claim reads it (F-0528)
		{tickPrompt, true, true},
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

func readMsg(min int, id string, calls ...ttool) string {
	return tmsg{ts: at(min), id: id, req: "r" + id, c: cc(1, 0, 0, 0), tools: calls}.line("s")
}

// TestFrictionCountsTheSession (F-0687 crit. 1, 2, 3): typed messages, the
// interruptions, the compactions and the reads, with a repeat of a path in
// the same session counted as a re-read; harness messages count for none.
func TestFrictionCountsTheSession(t *testing.T) { // F-0687 crit. 1, 2, 3
	in := fixture(t)
	in.ProjectDir = "/w/p"
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", readCall("t1", "/w/p/a.go"), readCall("t2", "/w/p/b.go")),
		userLine("s", at(2), "notice", map[string]any{"isMeta": true}),
		readMsg(3, "m2", readCall("t3", "/w/p/a.go")),
		interruptLine(4, interruptedForToolUse),
		userLine("s", at(5), "SUMMARY", map[string]any{"isCompactSummary": true}),
		userLine("s", at(6), "again", nil),
		userLine("s", at(6), "<local-command-stdout>Set model</local-command-stdout>", nil), // command output: no person typed it
		userLine("s", at(6), "<command-name>/model</command-name>", nil),                    // a slash command the person typed counts
		userLine("s", at(6), interruptedByUser, nil),                                        // the same note as plain string content
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	got := frictionOf(t, in, "F-0001")
	want := &Friction{Prompts: 3, Interrupts: 2, Compactions: 1, Reads: 3, DistinctFiles: 2, Rereads: 1, TopRereads: []PathCount{{"a.go", 1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("friction = %+v, want %+v", got, want)
	}
}

// TestRereadIsPerSession (F-0687 crit. 3): the same file read once in each of
// two sessions is not a re-read, and is one distinct file of the card — a compaction or a new session makes reading
// again legitimate.
func TestRereadIsPerSession(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	for _, s := range []string{"s", "s2"} {
		writeLines(t, in.Roots[0], "-tmp-p/"+s+".jsonl",
			userLine(s, at(0), "go", nil),
			tmsg{ts: at(1), id: "m" + s, req: "r" + s, c: cc(1, 0, 0, 0), tools: []ttool{readCall("t"+s, "/w/p/a.go")}}.line(s))
		turnBind(t, in.CacheDir, s, "F-0001", at(-5), false)
	}
	got := frictionOf(t, in, "F-0001")
	if got.Reads != 2 || got.DistinctFiles != 1 || got.Rereads != 0 || len(got.TopRereads) != 0 {
		t.Fatalf("friction = %+v, want 2 reads, 1 distinct, 0 re-reads", got)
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
		readMsg(1, "m1", readCall("t1", "/w/p/a.go")),
		userLine("s", at(11), "now the other", nil),
		readMsg(12, "m2", readCall("t2", "/w/p/a.go")),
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
	in.ProjectDir = "/w/p"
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
			lines = append(lines, readMsg(n, "m"+strconv.Itoa(n), readCall("t"+strconv.Itoa(n), p)))
		}
	}
	// a.go is read a third time: it leads the list
	lines = append(lines, readMsg(n+1, "mx", readCall("tx", "/w/p/a.go")))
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
	in.ProjectDir = "/w/p"
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "please "+marker, nil),
		readMsg(1, "m1", readCall("t1", "/w/p/a.go"), readCall("t2", "/w/p/a.go")),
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
	// the snapshot's file set is local: neither its key nor a path hash reaches the anchor or the JSON (crit. 7)
	sum := sha256.Sum256([]byte("/w/p/a.go"))
	for _, leak := range []string{`"files"`, hex.EncodeToString(sum[:8])} {
		if strings.Contains(doc, leak) || strings.Contains(string(raw), leak) {
			t.Fatalf("%s leaked into the anchor or the JSON:\n%s\n%s", leak, doc, raw)
		}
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

// TestRelPathRootsAtTheProject (F-0687 crit. 3, 7): a path is named only
// against the project root — a worktree's copy and the main checkout's are the
// same name; anything outside, a home path included, has none.
func TestRelPathRootsAtTheProject(t *testing.T) { // F-0687 crit. 3, 7
	root, wt := "/w/p", "/w/p/.claude/worktrees/wt"
	for _, c := range []struct{ path, root, want string }{
		{"/w/p/internal/a.go", root, "internal/a.go"},
		{wt + "/internal/a.go", root, "internal/a.go"},
		{"/w/p/internal/a.go", wt, "internal/a.go"}, // a root given as a worktree is the project above it
		{"/w/p/../p/internal/a.go", root, "internal/a.go"},
		{"/w/p/internal/a.go", "", ""},
		{"/etc/hosts", root, ""},
		{"/w/pp/a.go", root, ""},
		{"~/.ssh/id_rsa", root, ""},
		{"internal/a.go", root, ""},
		{"/w/other/a.go", root, ""},
		{"/w/p/../other/a.go", root, ""},         // a lexical escape never names a path outside
		{"/w/p/internal/../../q/a.go", root, ""}, // nor through a folder inside the root
	} {
		if got := relPath(c.path, c.root); got != c.want {
			t.Errorf("relPath(%q, %q) = %q, want %q", c.path, c.root, got, c.want)
		}
	}
}

// TestFrictionNamesOnlyProjectPaths (F-0687 crit. 3, 7): the root is the
// project's, not the line's cwd — a session started above the project, or one
// that `cd`ed into a folder, never names a path outside it, and a file keeps
// its folder.
func TestFrictionNamesOnlyProjectPaths(t *testing.T) { // F-0687 crit. 3, 7
	in := fixture(t)
	in.ProjectDir = "/home/u/rockt/cerne"
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	var lines []string
	lines = append(lines, userLine("s", at(0), "go", nil))
	paths := []string{"/home/u/.ssh/config", "/home/u/rockt/hub/secrets.env", "/home/u/rockt/cerne/internal/cost/a.go", "/home/u/rockt/cerne/ui/a.go"}
	n := 0
	for pass := 0; pass < 2; pass++ {
		for _, p := range paths {
			n++
			lines = append(lines, readMsg(n, "m"+strconv.Itoa(n), readCall("t"+strconv.Itoa(n), p)))
		}
	}
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl", lines...)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	got := frictionOf(t, in, "F-0001")
	want := []PathCount{{"internal/cost/a.go", 1}, {"ui/a.go", 1}}
	if got.Rereads != 4 || !reflect.DeepEqual(got.TopRereads, want) {
		t.Fatalf("friction = %+v, want 4 re-reads naming only %v", got, want)
	}
	in.ProjectDir = ""
	if got := frictionOf(t, in, "F-0001"); got.Rereads != 4 || len(got.TopRereads) != 0 {
		t.Fatalf("with no project root: %+v, want the numbers and no name", got)
	}
}

// TestRereadsDoNotDependOnTheEntityFilter (F-0687 crit. 3): a file read under
// F-0001 and read again under F-0002 is a re-read for F-0002 whether the
// project view or the single-id path computes it.
func TestRereadsDoNotDependOnTheEntityFilter(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	saveFeature(t, in.RepoDir, "F-0002", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", readCall("t1", "/w/p/a.go")),
		readMsg(12, "m2", readCall("t2", "/w/p/a.go")),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	turnBind(t, in.CacheDir, "s", "F-0002", at(10), false)
	whole := frictionOf(t, in, "F-0002")
	single := compute(t, in, "F-0002").Friction
	if whole.Rereads != 1 || !reflect.DeepEqual(whole, single) {
		t.Fatalf("project view %+v, single id %+v, want the same, 1 re-read", whole, single)
	}
}

// TestRereadsAreKeyedPerContextAndByFile (F-0687 crit. 3): a subagent reading
// what the main read is not a re-read, a worktree's copy of a file is the same
// file, and a compaction inside a sidechain is not the card's.
func TestRereadsAreKeyedPerContextAndByFile(t *testing.T) { // F-0687 crit. 2, 3
	in := fixture(t)
	in.ProjectDir = "/w/p"
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", readCall("t1", "/w/p/a.go")),
		readMsg(2, "m2", readCall("t2", "/w/p/.claude/worktrees/wt/a.go")), // the same file
	)
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-a1.jsonl",
		tmsg{ts: at(3), id: "x", req: "rx", agent: "a1", c: cc(1, 0, 0, 0), tools: []ttool{readCall("t3", "/w/p/a.go")}}.line("s"),
		userLine("s", at(4), "SUMMARY", map[string]any{"isCompactSummary": true, "isSidechain": true, "agentId": "a1"}),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	got := frictionOf(t, in, "F-0001")
	if got.Reads != 3 || got.DistinctFiles != 1 || got.Rereads != 1 || got.Compactions != 0 {
		t.Fatalf("friction = %+v, want 3 reads, 1 distinct (one file, in two contexts), 1 re-read, 0 compactions", got)
	}
}

// TestFrictionUndercountIsNotMeasured (F-0687 crit. 6): when one of an
// entity's files lacks the measure (a snapshot from before), the card reads as
// not measured rather than showing an undercount.
func TestFrictionUndercountIsNotMeasured(t *testing.T) { // F-0687 crit. 6
	k1, k2 := aggKey{"F-0001", "s", "-tmp-p/s.jsonl"}, aggKey{"F-0001", "s", "-tmp-p/s/subagents/agent-a.jsonl"}
	agg := map[aggKey]*fileAgg{k1: {Messages: 1, Friction: &fileFriction{Prompts: 2}}, k2: {Messages: 1}}
	if s := shares(agg)["F-0001"]; s.Friction != nil {
		t.Fatalf("Friction = %+v, want nil: one file has no measure", s.Friction)
	}
	agg[k2].Friction = &fileFriction{}
	if s := shares(agg)["F-0001"]; s.Friction == nil || s.Friction.Prompts != 2 {
		t.Fatalf("Friction = %+v, want the sum when every file has it", s.Friction)
	}
	// A Copilot log carries no transcript to measure: it never voids the
	// measure of the Claude Code files beside it.
	cp := aggKey{"F-0001", "c", "copilot/c/events.jsonl"}
	agg[cp] = &fileAgg{Messages: 1}
	if s := shares(agg)["F-0001"]; s.Friction == nil || s.Friction.Prompts != 2 {
		t.Fatalf("Friction = %+v, want the Claude Code sum beside a Copilot log", s.Friction)
	}
}

// TestLocalOutputInEitherShape (F-0687 crit. 1): command output does not count
// as a typed message whether the harness writes it as a string or as a text
// block, the two shapes isInterruption already reads.
func TestLocalOutputInEitherShape(t *testing.T) { // F-0687 crit. 1
	for _, c := range []struct {
		content string
		want    bool
	}{
		{`"<local-command-stdout>Set model</local-command-stdout>"`, true},
		{`[{"type":"text","text":"<local-command-stdout>Set model</local-command-stdout>"}]`, true},
		{`[{"type":"text","text":"<local-command-stderr>x</local-command-stderr>"}]`, true},
		{`"fix the test"`, false},
		{`[{"type":"text","text":"fix the test"}]`, false},
		{`[{"type":"tool_result","content":"<local-command-stdout>"}]`, false},
	} {
		if got := localOutput(json.RawMessage(c.content)); got != c.want {
			t.Errorf("localOutput(%s) = %v, want %v", c.content, got, c.want)
		}
	}
}

// TestACompactionResetsTheReReads (F-0687 crit. 3): after a compaction of the
// main context reading a file again is legitimate, so it is no re-read; two
// reads before the compaction are one. A subagent's context is not reset by
// the main's compaction, and the reset happens whatever entity wants it.
func TestACompactionResetsTheReReads(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	saveFeature(t, in.RepoDir, "F-0002", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", readCall("t1", "/w/p/a.go")),
		readMsg(2, "m2", readCall("t2", "/w/p/a.go")), // a re-read
		userLine("s", at(3), "SUMMARY", map[string]any{"isCompactSummary": true}),
		readMsg(4, "m3", readCall("t3", "/w/p/a.go")), // after the compaction: legitimate
		readMsg(5, "m4", readCall("t4", "/w/p/b.go")),
		userLine("s", at(11), "SUMMARY", map[string]any{"isCompactSummary": true}), // F-0002 holds this one
		readMsg(12, "m5", readCall("t5", "/w/p/b.go")),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	turnBind(t, in.CacheDir, "s", "F-0002", at(10), false)
	one, two := frictionOf(t, in, "F-0001"), frictionOf(t, in, "F-0002")
	if one.Rereads != 1 || one.Reads != 4 || one.Compactions != 1 {
		t.Fatalf("F-0001 = %+v, want 4 reads, 1 re-read, 1 compaction", one)
	}
	if two.Rereads != 0 || two.Reads != 1 || two.Compactions != 1 {
		t.Fatalf("F-0002 = %+v: b.go was read before a compaction held by F-0002, so no re-read", two)
	}
	if single := compute(t, in, "F-0002").Friction; !reflect.DeepEqual(single, two) {
		t.Fatalf("single id %+v, project view %+v", single, two)
	}
}

// TestDistinctFilesAreDistinctPerCard (F-0687 crit. 3): the union over the
// card's sessions and files, kept as hashes in the snapshot and never as a
// path in the anchor.
func TestDistinctFilesAreDistinctPerCard(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	for _, s := range []string{"s", "s2"} {
		writeLines(t, in.Roots[0], "-tmp-p/"+s+".jsonl",
			userLine(s, at(0), "go", nil),
			tmsg{ts: at(1), id: "m" + s, req: "r" + s, c: cc(1, 0, 0, 0), tools: []ttool{readCall("t"+s, "/w/p/a.go"), readCall("u"+s, "rel/b.go")}}.line(s))
		turnBind(t, in.CacheDir, s, "F-0001", at(-5), false)
	}
	got := frictionOf(t, in, "F-0001")
	if got.Reads != 4 || got.DistinctFiles != 2 || got.Rereads != 0 {
		t.Fatalf("friction = %+v, want 4 reads, 2 distinct, 0 re-reads", got)
	}
	raw, _ := json.Marshal(compute(t, in, "F-0001"))
	if strings.Contains(string(raw), "a.go") || strings.Contains(string(raw), "rel/b.go") {
		t.Fatalf("a path reached the report: %s", raw)
	}
}

// TestCompactionResetsWhoeverHoldsIt (F-0687 crit. 3): a compaction held by
// F-0001 forgets the main context's reads even for the F-0002 view that does
// not collect F-0001, so F-0002 re-reading after it is no re-read.
func TestCompactionResetsWhoeverHoldsIt(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	saveFeature(t, in.RepoDir, "F-0002", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(8, "m1", readCall("t1", "/w/p/a.go")),                             // F-0001
		userLine("s", at(9), "SUMMARY", map[string]any{"isCompactSummary": true}), // F-0001's compaction
		readMsg(12, "m2", readCall("t2", "/w/p/a.go")),                            // F-0002
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	turnBind(t, in.CacheDir, "s", "F-0002", at(10), false)
	if got := compute(t, in, "F-0002").Friction; got == nil || got.Rereads != 0 || got.Reads != 1 {
		t.Fatalf("single id F-0002 = %+v, want 1 read, 0 re-reads", got)
	}
	if got := frictionOf(t, in, "F-0002"); got.Rereads != 0 {
		t.Fatalf("project view F-0002 = %+v, want 0 re-reads", got)
	}
}

// TestMainCompactionLeavesTheSubagentsContext (F-0687 crit. 3): a subagent that
// read a file before and after the main thread's compaction re-read it; the
// main's own read after the compaction is not one.
func TestMainCompactionLeavesTheSubagentsContext(t *testing.T) { // F-0687 crit. 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		readMsg(1, "m1", readCall("t1", "/w/p/a.go")),
		userLine("s", at(3), "SUMMARY", map[string]any{"isCompactSummary": true}),
		readMsg(5, "m3", readCall("t3", "/w/p/a.go")), // main, after its compaction
	)
	writeLines(t, in.Roots[0], "-tmp-p/s/subagents/agent-a1.jsonl",
		tmsg{ts: at(2), id: "x1", req: "rx1", agent: "a1", c: cc(1, 0, 0, 0), tools: []ttool{readCall("s1", "/w/p/a.go")}}.line("s"),
		tmsg{ts: at(4), id: "x2", req: "rx2", agent: "a1", c: cc(1, 0, 0, 0), tools: []ttool{readCall("s2", "/w/p/a.go")}}.line("s"),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	got := frictionOf(t, in, "F-0001")
	if got.Reads != 4 || got.Rereads != 1 || got.Compactions != 1 {
		t.Fatalf("friction = %+v, want 4 reads, 1 re-read (the subagent's), 1 compaction", got)
	}
}

// TestProjectTopRereadsSumEveryCard (B-0186): the project view's list counts a
// path over every card and is cut once, at the end, so it is the same whatever
// the order the cards are folded in. z.go, re-read least in each card, is the
// project's most re-read file; a card read from its stamp adds the paths the
// stamp kept.
func TestProjectTopRereadsSumEveryCard(t *testing.T) { // B-0186
	in := fixture(t)
	in.ProjectDir = "/w/p"
	for _, card := range []string{"1", "2", "3"} {
		id, sess := "F-000"+card, "s"+card
		saveFeature(t, in.RepoDir, id, "in_development")
		lines := []string{userLine(sess, at(0), "go", nil)}
		read := func(path string) {
			n := strconv.Itoa(len(lines))
			lines = append(lines, tmsg{ts: at(len(lines)), id: sess + "m" + n, req: sess + "r" + n, c: cc(1, 0, 0, 0), tools: []ttool{readCall(sess+"t"+n, path)}}.line(sess))
		}
		for _, own := range []string{"a", "b", "c", "d", "e"} {
			for range 3 {
				read("/w/p/" + own + card + ".go")
			}
		}
		read("/w/p/z.go")
		read("/w/p/z.go")
		writeLines(t, in.Roots[0], "-tmp-p/"+sess+".jsonl", lines...)
		turnBind(t, in.CacheDir, sess, id, at(-5), false)
	}
	stamp := stampReport("F-0004", cc(1, 0, 0, 0), 1)
	stamp.Friction = &Friction{Rereads: 5, TopRereads: []PathCount{{"a1.go", 3}, {"z.go", 2}}}
	saveFeature(t, in.RepoDir, "F-0004", "done")
	writeResult(t, in.RepoDir, "F-0004", mustStamp(t, resultDoc("F-0004"), stamp))
	turnBind(t, in.CacheDir, "s4", "F-0004", at(-5), false) // its transcript is gone

	want := []PathCount{{"a1.go", 5}, {"z.go", 5}, {"a2.go", 2}, {"a3.go", 2}, {"b1.go", 2}}
	for range 20 { // a map's order changes from one run to the next
		got := compute(t, in, "").Friction
		if got.Rereads != 38 || !reflect.DeepEqual(got.TopRereads, want) {
			t.Fatalf("project friction = %+v, want 38 re-reads and %v", got, want)
		}
	}
}
