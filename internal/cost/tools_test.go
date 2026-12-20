package cost

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// toolResultLine is a user line answering one call with the given result content.
func toolResultLine(min int, id string, isErr bool, content any) string {
	return userLine("s", at(min), []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isErr, "content": content}}, nil)
}

// TestReadSessionToolCalls (F-0685 crit. 1, 2): each tool_use counts once by
// id (streaming repeats lines), a failure is the result's is_error, the
// returned bytes are the text blocks' length and images count apart.
func TestReadSessionToolCalls(t *testing.T) { // F-0685 crit. 1, 2; F-0687 crit. 3: a Read carries its path and the session's cwd
	root := t.TempDir()
	bash1 := ttool{id: "t1", name: "Bash", input: map[string]any{"command": "go test"}}
	bash2 := ttool{id: "t2", name: "Bash", input: map[string]any{"command": "ls"}}
	read := ttool{id: "t3", name: "Read", input: map[string]any{"file_path": "/w/p/a.go"}}
	mcp := ttool{id: "t4", name: "mcp__browser__browser_batch", input: map[string]any{}}
	p := writeLines(t, root, "-tmp-p/s.jsonl",
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{bash1}}.line("s"),
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{bash1, bash2}}.line("s"), // repeats t1
		tmsg{ts: at(2), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{read}, cwd: "/w/p"}.line("s"),
		tmsg{ts: at(3), id: "m2", req: "r2", c: cc(1, 0, 0, 1), tools: []ttool{mcp}}.line("s"),
		toolResultLine(4, "t1", true, "boom"),
		toolResultLine(5, "t2", false, "ok"),
		toolResultLine(6, "t3", false, "12345"),
		toolResultLine(7, "t4", false, []any{
			map[string]any{"type": "text", "text": "abc"},
			map[string]any{"type": "image", "source": map[string]any{"data": "AAAA"}},
			map[string]any{"type": "image", "source": map[string]any{"data": "BBBB"}},
		}),
	)
	_, ticks, err := readSession("s", []tfile{{rel: "-tmp-p/s.jsonl", abs: p}})
	if err != nil {
		t.Fatal(err)
	}
	var calls []toolCall
	var results []toolRes
	for _, k := range ticks {
		calls = append(calls, k.calls...)
		results = append(results, k.results...)
	}
	wantCalls := []toolCall{{id: "t1", name: "Bash"}, {id: "t2", name: "Bash"}, {id: "t3", name: "Read", path: "/w/p/a.go", cwd: "/w/p"}, {id: "t4", name: "mcp__browser__browser_batch"}}
	if !reflect.DeepEqual(calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", calls, wantCalls)
	}
	wantRes := []toolRes{{"t1", true, 4, 0}, {"t2", false, 2, 0}, {"t3", false, 5, 0}, {"t4", false, 3, 2}}
	if !reflect.DeepEqual(results, wantRes) {
		t.Fatalf("results = %v, want %v", results, wantRes)
	}
}

func toolsOf(t *testing.T, in Inputs, id string) *ToolUse {
	t.Helper()
	r := compute(t, in, "")
	s := r.perEntity[id]
	if s == nil || s.Tools == nil {
		t.Fatalf("no tools for %s: %+v", id, s)
	}
	return s.Tools
}

// TestToolsFollowTheBindingInForce (F-0685 crit. 1): a call counts for the
// entity the binding in force gives its message, and its failure and volume
// for the entity of the call — even when the result arrives after the switch.
func TestToolsFollowTheBindingInForce(t *testing.T) { // F-0685 crit. 1
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	saveFeature(t, in.RepoDir, "F-0002", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		asst(at(1), "m1", tool("t1", "Bash", map[string]any{"command": "x"})),
		asst(at(12), "m2", tool("t2", "Read", map[string]any{"file_path": "a"})),
		toolResultLine(13, "t1", true, "boom"),   // after the switch, still F-0001's call
		toolResultLine(14, "t2", false, "12345"), // F-0002's call
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	turnBind(t, in.CacheDir, "s", "F-0002", at(10), false)
	got1 := toolsOf(t, in, "F-0001").ByRole
	got2 := toolsOf(t, in, "F-0002").ByRole
	if want := map[string]map[string]ToolStat{"main": {"Bash": {Calls: 1, Failed: 1, Bytes: 4}}}; !reflect.DeepEqual(got1, want) {
		t.Fatalf("F-0001 = %v, want %v", got1, want)
	}
	if want := map[string]map[string]ToolStat{"main": {"Read": {Calls: 1, Bytes: 5}}}; !reflect.DeepEqual(got2, want) {
		t.Fatalf("F-0002 = %v, want %v", got2, want)
	}
}

// TestToolsCountSubagentsByType (F-0685 crit. 1, 3): a subagent's calls count
// under its role; the card counts the subagents it opened by agentType, "subagent"
// when the type is unknown, with each type's calls.
func TestToolsCountSubagentsByType(t *testing.T) { // F-0685 crit. 1, 3
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	root := in.Roots[0]
	writeLines(t, root, "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		asst(at(1), "m1", tool("t1", "Agent", map[string]any{"subagent_type": "dev"})),
		toolResultLine(9, "t1", false, "done"),
	)
	sub := func(agent string, calls ...ttool) {
		writeLines(t, root, "-tmp-p/s/subagents/agent-"+agent+".jsonl",
			tmsg{ts: at(2), id: "x" + agent, req: "r" + agent, agent: agent, c: cc(1, 0, 0, 0), tools: calls}.line("s"),
			tmsg{ts: at(3), id: "y" + agent, req: "q" + agent, agent: agent, c: cc(1, 0, 0, 0), tools: []ttool{{id: agent + "z", name: "Read", input: map[string]any{}}}}.line("s"),
		)
	}
	sub("a1", tool("a1t", "Bash", map[string]any{"command": "go test"}))
	sub("a2", tool("a2t", "Grep", map[string]any{}))
	writeMeta(t, root, "s", "a1", "dev")
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	tl := toolsOf(t, in, "F-0001")
	if want := map[string]SubagentStat{"dev": {Count: 1, Calls: 2}, subagentKind: {Count: 1, Calls: 2}}; !reflect.DeepEqual(tl.Subagents, want) {
		t.Fatalf("subagents = %v, want %v", tl.Subagents, want)
	}
	if got := tl.ByRole["builder"]["Bash"].Calls; got != 1 {
		t.Fatalf("builder Bash calls = %d, want 1 (roles %v)", got, tl.ByRole)
	}
	if got := tl.ByRole["other"]["Grep"].Calls; got != 1 {
		t.Fatalf("other Grep calls = %d, want 1 (roles %v)", got, tl.ByRole)
	}
	if got := tl.ByRole["main"]["Agent"].Calls; got != 1 {
		t.Fatalf("main Agent calls = %d, want 1", got)
	}
}

// TestToolsNotMeasuredIsNotZero (F-0685 crit. 6): a file share without the
// measure (a snapshot from before) folds to no Tools at all, and so does one
// with no call: never an empty measure that reads as zero.
func TestToolsNotMeasuredIsNotZero(t *testing.T) { // F-0685 crit. 6
	var old fileAgg
	if err := json.Unmarshal([]byte(`{"messages":1,"buckets":[],"timed":true}`), &old); err != nil {
		t.Fatal(err)
	}
	k := aggKey{"F-0001", "s", "-tmp-p/s.jsonl"}
	if s := shares(map[aggKey]*fileAgg{k: &old})["F-0001"]; s.Tools != nil {
		t.Fatalf("old snapshot: Tools = %+v, want nil (not measured)", s.Tools)
	}
	if s := shares(map[aggKey]*fileAgg{k: {Messages: 1, Tooled: true}})["F-0001"]; s.Tools != nil {
		t.Fatalf("no call: Tools = %+v, want nil", s.Tools)
	}
}

// TestStampCarriesToolsWithoutContent (F-0685 crit. 6, 7, 8): the v1 anchor
// and `cost --json` hold the same measure; a marker in a call's input and in
// its result is in neither; an MCP tool keeps its full name; an anchor from
// before reads as not measured.
func TestStampCarriesToolsWithoutContent(t *testing.T) { // F-0685 crit. 6, 7, 8
	const marker = "SEGREDO-F0685"
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "in_development")
	writeLines(t, in.Roots[0], "-tmp-p/s.jsonl",
		userLine("s", at(0), "go", nil),
		asst(at(1), "m1", tool("t1", "mcp__plug__do_it", map[string]any{"q": marker}), tool("t2", "Bash", map[string]any{"command": "echo " + marker})),
		toolResultLine(2, "t1", false, marker+" and more"),
		toolResultLine(3, "t2", true, []any{map[string]any{"type": "text", "text": marker}}),
	)
	turnBind(t, in.CacheDir, "s", "F-0001", at(-5), false)
	r := compute(t, in, "F-0001")
	if r.Tools == nil {
		t.Fatal("Report.Tools = nil")
	}
	want := map[string]map[string]ToolStat{"main": {
		"mcp__plug__do_it": {Calls: 1, Bytes: int64(len(marker + " and more"))},
		"Bash":             {Calls: 1, Failed: 1, Bytes: int64(len(marker))},
	}}
	if !reflect.DeepEqual(r.Tools.ByRole, want) {
		t.Fatalf("tools = %v, want %v", r.Tools.ByRole, want)
	}
	doc := mustStamp(t, resultDoc("F-0001"), r)
	raw, _ := json.Marshal(r)
	if strings.Contains(doc, marker) || strings.Contains(string(raw), marker) {
		t.Fatalf("the marker leaked into the anchor or the JSON:\n%s\n%s", doc, raw)
	}
	a, ok := anchor(doc)
	if !ok || !reflect.DeepEqual(a.Tools, r.Tools) {
		t.Fatalf("anchor tools = %+v, want %+v", a.Tools, r.Tools)
	}
	if !strings.Contains(string(raw), `"tools":{"by_role":`) {
		t.Fatalf("cost --json lacks tools: %s", raw)
	}
	old, ok := anchor(mustStamp(t, resultDoc("F-0002"), stampReport("F-0002", cc(1, 0, 0, 0), 1)))
	if !ok || old.Tools != nil {
		t.Fatalf("an anchor without tools reads as %+v, want nil", old.Tools)
	}
}

// TestReadSessionCountsEachResultOnce (F-0685 crit. 1, 2): the same
// tool_result twice in a session (a repeated line, a resumed copy in another
// file) adds its failure, bytes and images once, so Failed never exceeds Calls.
func TestReadSessionCountsEachResultOnce(t *testing.T) { // F-0685 crit. 1, 2
	root := t.TempDir()
	call := ttool{id: "t1", name: "Bash", input: map[string]any{"command": "x"}}
	res := toolResultLine(3, "t1", true, "boom")
	p := writeLines(t, root, "-tmp-p/s.jsonl",
		tmsg{ts: at(1), id: "m1", req: "r1", c: cc(1, 0, 0, 1), tools: []ttool{call}}.line("s"), res, res)
	q := writeLines(t, root, "-tmp-p/s/subagents/agent-x.jsonl", res)
	_, ticks, err := readSession("s", []tfile{{rel: "-tmp-p/s.jsonl", abs: p}, {rel: "-tmp-p/s/subagents/agent-x.jsonl", abs: q}})
	if err != nil {
		t.Fatal(err)
	}
	var results []toolRes
	for _, k := range ticks {
		results = append(results, k.results...)
	}
	if want := []toolRes{{"t1", true, 4, 0}}; !reflect.DeepEqual(results, want) {
		t.Fatalf("results = %v, want %v", results, want)
	}
}

// TestToolsKeepSubagentsWithoutCalls (F-0685 crit. 3): subagents opened with no
// tool call anywhere still read as a measure, not as nothing.
func TestToolsKeepSubagentsWithoutCalls(t *testing.T) { // F-0685 crit. 3
	k := aggKey{"F-0001", "s", "-tmp-p/s/subagents/agent-a.jsonl"}
	s := shares(map[aggKey]*fileAgg{k: {Messages: 1, Tooled: true, Sub: "dev", Opened: true}})["F-0001"]
	if s.Tools == nil || s.Tools.Subagents["dev"].Count != 1 {
		t.Fatalf("Tools = %+v, want 1 dev subagent kept", s.Tools)
	}
}
