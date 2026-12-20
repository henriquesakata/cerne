package cost

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var twBase = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

// tline is one transcript line at twBase + sec seconds.
func twLine(sec int, typ string, content any, extra string) string {
	b, _ := json.Marshal(map[string]any{
		"type": typ, "timestamp": twBase.Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z"),
		"message": map[string]any{"role": typ, "content": content},
	})
	return strings.TrimSuffix(string(b), "}") + extra + "}"
}

func twUser(sec int, text string) string { return twLine(sec, "user", text, "") }

func twResult(sec int, id string) string {
	return twLine(sec, "user", []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"}}, "")
}

func twUse(sec int, id, name string, input map[string]any) string {
	return twLine(sec, "assistant", []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}}, "")
}

// turnSession writes a main transcript and, when sub is not nil, one subagent
// transcript, in Claude Code's layout: <dir>/<sess>.jsonl and
// <dir>/<sess>/subagents/agent-x.jsonl.
func twSession(t *testing.T, main, sub []string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sess-1.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(main, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if sub != nil {
		subDir := filepath.Join(dir, "sess-1", "subagents")
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subDir, "agent-x.jsonl"), []byte(strings.Join(sub, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// F-0548 crit. 12: the web calls of the turn, the subagents' included, and
// whether a research was recorded in it.
func TestTurnWebResearch(t *testing.T) {
	search := map[string]any{"query": "sdd pains"}
	for name, tc := range map[string]struct {
		main, sub  []string
		calls      int
		registered bool
	}{
		"three calls, one in a subagent": {
			main:  []string{twUser(0, "pesquise"), twUse(1, "t1", "WebSearch", search), twResult(2, "t1"), twUse(3, "t2", "WebFetch", map[string]any{"url": "https://a"}), twResult(4, "t2"), twUse(5, "t3", "Agent", map[string]any{"prompt": "x"})},
			sub:   []string{twUser(5, "prompt"), twUse(6, "s1", "WebSearch", search)},
			calls: 3,
		},
		"two calls": {
			main:  []string{twUser(0, "pesquise"), twUse(1, "t1", "WebSearch", search), twResult(2, "t1"), twUse(3, "t2", "WebFetch", map[string]any{"url": "https://a"})},
			calls: 2,
		},
		"three calls and research new in the turn": {
			main: []string{twUser(0, "pesquise"), twUse(1, "t1", "WebSearch", search), twUse(2, "t2", "WebSearch", search), twUse(3, "t3", "WebFetch", map[string]any{"url": "u"}),
				twUse(4, "t4", "Bash", map[string]any{"command": "cerne research new \"q\" --file b.md"})},
			calls: 3, registered: true,
		},
		"three calls and the MCP tool in the turn": {
			main: []string{twUser(0, "pesquise"), twUse(1, "t1", "WebSearch", search), twUse(2, "t2", "WebSearch", search), twUse(3, "t3", "WebFetch", map[string]any{"url": "u"}),
				twUse(4, "t4", "mcp__cerne__research_new", map[string]any{"question": "q"})},
			calls: 3, registered: true,
		},
		"three calls in an earlier turn, none in this one": {
			main: []string{twUser(0, "pesquise"), twUse(1, "t1", "WebSearch", search), twUse(2, "t2", "WebSearch", search), twUse(3, "t3", "WebFetch", map[string]any{"url": "u"}),
				twUser(10, "obrigado"), twUse(11, "t4", "Read", map[string]any{"file_path": "x"})},
			calls: 0,
		},
		"research new in an earlier turn only": {
			main: []string{twUser(0, "registre"), twUse(1, "t1", "Bash", map[string]any{"command": "cerne research new q"}),
				twUser(10, "pesquise"), twUse(11, "t2", "WebSearch", search), twUse(12, "t3", "WebSearch", search), twUse(13, "t4", "WebSearch", search)},
			calls: 3,
		},
		"a subagent call from before the turn is not counted": {
			main:  []string{twUser(0, "a"), twUser(20, "b"), twUse(21, "t1", "WebSearch", search)},
			sub:   []string{twUse(5, "s1", "WebSearch", search), twUse(25, "s2", "WebSearch", search)},
			calls: 2,
		},
		// Claude Code writes user lines nobody typed: a skill's expansion
		// (isMeta, sourceToolUseID), a task notification (origin), a compaction
		// summary and a sidechain prompt. None starts a turn.
		"user lines nobody typed do not reset the turn": {
			main: []string{twUser(0, "pesquise"), twUse(1, "t1", "WebSearch", search),
				twLine(2, "user", []any{map[string]any{"type": "text", "text": "Base directory for this skill: /x"}}, `,"isMeta":true,"sourceToolUseID":"t1"`),
				twUse(3, "t2", "WebSearch", search),
				twLine(4, "user", "<task-notification>done</task-notification>", `,"origin":{"kind":"task-notification"}`),
				twUse(5, "t3", "WebFetch", map[string]any{"url": "u"}),
				twLine(6, "user", "summary of the conversation", `,"isCompactSummary":true`),
				twLine(7, "user", "side prompt", `,"isSidechain":true`)},
			calls: 3,
		},
		"cerne with flags before research new is a record": {
			main:  []string{twUser(0, "a"), twUse(1, "t1", "Bash", map[string]any{"command": "./bin/cerne --dir /p research new \"q\" --file b.md"})},
			calls: 0, registered: true,
		},
		"research list is not a record": {
			main:  []string{twUser(0, "a"), twUse(1, "t1", "Bash", map[string]any{"command": "cerne research list"})},
			calls: 0,
		},
		"a research new whose result is an error is not a record": {
			main: []string{twUser(0, "a"), twUse(1, "t1", "Bash", map[string]any{"command": "cerne research new q"}),
				twLine(2, "user", []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "is_error": true, "content": "refused"}}, "")},
			calls: 0,
		},
		"no user line: subagent calls are not counted, the main ones are": {
			main:  []string{twUse(1, "t1", "WebSearch", search)},
			sub:   []string{twUse(2, "s1", "WebSearch", search)},
			calls: 1,
		},
		"a repeated line counts once": {
			main:  []string{twUser(0, "a"), twUse(1, "t1", "WebSearch", search), twUse(1, "t1", "WebSearch", search)},
			calls: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := twSession(t, tc.main, tc.sub)
			calls, registered, err := TurnWebResearch(path)
			if err != nil || calls != tc.calls || registered != tc.registered {
				t.Fatalf("TurnWebResearch = %d, %v, %v; want %d, %v", calls, registered, err, tc.calls, tc.registered)
			}
		})
	}
	if _, _, err := TurnWebResearch(filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Error("a missing transcript must be an error, the caller stays silent")
	}
}

// F-0646 crit. 4: the turn's edits, a subagent's included once it started in
// the turn; Bash is never an edit.
func TestTurnCallsCountsEdits(t *testing.T) {
	edit := map[string]any{"file_path": "x"}
	for name, tc := range map[string]struct {
		main, sub    []string
		calls, edits int
	}{
		"a read and a bash": {
			main:  []string{twUser(0, "a"), twUse(1, "t1", "Read", edit), twUse(2, "t2", "Bash", map[string]any{"command": "sed -i s/a/b/ x"})},
			calls: 2,
		},
		"each editing tool counts": {
			main: []string{twUser(0, "a"), twUse(1, "t1", "Edit", edit), twUse(2, "t2", "Write", edit),
				twUse(3, "t3", "MultiEdit", edit), twUse(4, "t4", "NotebookEdit", edit)},
			calls: 4, edits: 4,
		},
		"a subagent edit in the turn": {
			main:  []string{twUser(0, "a"), twUse(1, "t1", "Agent", map[string]any{"prompt": "x"})},
			sub:   []string{twUse(2, "s1", "Edit", edit)},
			calls: 2, edits: 1,
		},
		"a subagent edit before the last prompt is not the turn's": {
			main:  []string{twUser(0, "a"), twUser(20, "b"), twUse(21, "t1", "Read", edit)},
			sub:   []string{twUse(5, "s1", "Edit", edit)},
			calls: 1,
		},
		"an earlier turn's edit is not counted": {
			main:  []string{twUser(0, "a"), twUse(1, "t1", "Edit", edit), twUser(10, "b"), twUse(11, "t2", "Read", edit)},
			calls: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls, edits, err := TurnCalls(twSession(t, tc.main, tc.sub))
			if err != nil || calls != tc.calls || edits != tc.edits {
				t.Fatalf("TurnCalls = %d, %d, %v; want %d, %d", calls, edits, err, tc.calls, tc.edits)
			}
		})
	}
	if _, _, err := TurnCalls(filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Error("a missing transcript must be an error")
	}
}

// ponytail check: the pass over a large transcript stays cheap (the Stop hook
// runs it each turn). 30 MB of non-matching lines must read in well under a
// second.
func TestTurnWebResearchLargeTranscript(t *testing.T) {
	filler := twUser(1, "x") // a real user line first, then a lot of assistant text
	big := strings.Repeat("y", 4000)
	lines := []string{filler}
	for i := 0; i < 7500; i++ {
		lines = append(lines, twLine(2+i%50, "assistant", []any{map[string]any{"type": "text", "text": big}}, ""))
	}
	lines = append(lines, twUse(60, "w1", "WebSearch", map[string]any{"query": "q"}))
	path := twSession(t, lines, nil)
	start := time.Now()
	calls, _, err := TurnWebResearch(path)
	if err != nil || calls != 1 {
		t.Fatalf("calls = %d, %v", calls, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a %d MB transcript took %v", 7500*4000/1000000, d)
	}
	t.Log(fmt.Sprintf("30 MB transcript read in %v", time.Since(start)))
}

// B-0127: the desktop app marks the prompt the person typed with
// origin.kind "human"; it opens a turn. Any other origin is the harness's.
func TestTurnCallsDesktopPromptOpensTurn(t *testing.T) {
	edit := map[string]any{"file_path": "x"}
	earlier := []string{twUser(0, "a"), twUse(1, "t1", "Read", edit), twUse(2, "t2", "Read", edit), twUse(3, "t3", "Read", edit)}
	for name, tc := range map[string]struct {
		prompt string
		calls  int
	}{
		"a human origin starts the turn":           {twLine(10, "user", "question", `,"origin":{"kind":"human"}`), 1},
		"a null origin starts the turn":            {twLine(10, "user", "question", `,"origin":null`), 1},
		"no origin starts the turn":                {twUser(10, "question"), 1},
		"a task notification does not":             {twLine(10, "user", "<task-notification>x</task-notification>", `,"origin":{"kind":"task-notification","producer":"session-task","runId":"r"}`), 4},
		"a human origin on a tool result does not": {twLine(10, "user", []any{map[string]any{"type": "tool_result", "tool_use_id": "t3", "content": "ok"}}, `,"origin":{"kind":"human"}`), 4},
	} {
		t.Run(name, func(t *testing.T) { // B-0127
			main := append(append([]string{}, earlier...), tc.prompt, twUse(11, "t4", "Read", edit))
			calls, _, err := TurnCalls(twSession(t, main, nil))
			if err != nil || calls != tc.calls {
				t.Fatalf("TurnCalls = %d, %v; want %d", calls, err, tc.calls)
			}
		})
	}
}

func twErr(sec int, id string) string {
	return twLine(sec, "user", []any{map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": "boom"}}, "")
}

// writeSub writes a second subagent transcript, with its .meta.json when
// agentType is not empty.
func twExtraSub(t *testing.T, main, name, agentType string, lines []string) {
	t.Helper()
	subDir := filepath.Join(filepath.Dir(main), "sess-1", "subagents")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, name+".jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if agentType != "" {
		if err := os.WriteFile(filepath.Join(subDir, name+".meta.json"), []byte(`{"agentType":"`+agentType+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// F-0684 crit. 1
// F-0684 crit. 2
func TestTurnToolListByAgent(t *testing.T) {
	in := map[string]any{"x": "y"}
	main := twSession(t, []string{
		twUser(0, "go"),
		twUse(1, "m1", "Bash", in), twUse(2, "m2", "Read", in),
		twUse(3, "m2", "Read", in), // the same tool_use id again: once
	}, []string{
		twUse(-5, "old", "Grep", in), // before the turn: out
		twUse(4, "e1", "Grep", in), twErr(5, "e1"), twUse(6, "e2", "Grep", in),
	})
	twExtraSub(t, main, "agent-y", "", []string{twUse(7, "g1", "Glob", in)})
	twExtraSub(t, main, "agent-x", "Explore", []string{twUse(-5, "old", "Grep", in), twUse(4, "e1", "Grep", in), twErr(5, "e1"), twUse(6, "e2", "Grep", in)})
	got, err := TurnToolList(main)
	if err != nil {
		t.Fatal(err)
	}
	type k struct {
		agent, tool string
		failed      bool
	}
	count := map[k]int{}
	for _, c := range got {
		count[k{c.Agent, c.Tool, c.Failed}]++
		if c.At.IsZero() {
			t.Errorf("%+v has no time", c)
		}
	}
	want := map[k]int{
		{"main", "Bash", false}: 1, {"main", "Read", false}: 1,
		{"Explore", "Grep", true}: 1, {"Explore", "Grep", false}: 1,
		{"subagent", "Glob", false}: 1,
	}
	if len(count) != len(want) {
		t.Fatalf("calls = %v; want %v", count, want)
	}
	for key, n := range want {
		if count[key] != n {
			t.Errorf("%v = %d; want %d (all: %v)", key, count[key], n, count)
		}
	}
	if !got[0].At.Equal(twBase.Add(time.Second)) {
		t.Errorf("first call at %v; want the line's time", got[0].At)
	}
}

// F-0684 crit. 1
func TestTurnToolListCopilotIsEmpty(t *testing.T) {
	got, err := TurnToolList(filepath.Join("testdata", "copilot-turn", "synthetic-web-record-failed.events.jsonl"))
	if err != nil || len(got) != 0 {
		t.Fatalf("TurnToolList = %v, %v; want none", got, err)
	}
}

// F-0684 crit. 3
func TestTurnScanReadsOnce(t *testing.T) {
	in := map[string]any{"x": "y"}
	main := twSession(t, []string{twUser(0, "go"), twUse(1, "m1", "Bash", in)}, []string{twUse(2, "s1", "Read", in)})
	before := turnReads
	_, _ = TurnToolList(main)
	_, _, _ = TurnCalls(main)
	_, _ = TurnToolCalls(main)
	_, _, _ = TurnWebResearch(main)
	if n := turnReads - before; n != 1 {
		t.Fatalf("%d passes over the transcript; want 1", n)
	}
	for name, path := range map[string]string{
		"main":     main,
		"subagent": filepath.Join(filepath.Dir(main), "sess-1", "subagents", "agent-x.jsonl"),
	} {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		line := twUse(9, "n-"+name, "Edit", in)
		if name == "main" {
			line = twUse(8, "n-"+name, "Edit", in)
		}
		_, _ = f.WriteString(line + "\n")
		f.Close()
		before = turnReads
		_, _, _ = TurnCalls(main)
		if turnReads-before != 1 {
			t.Errorf("a new line in the %s transcript must read again", name)
		}
	}
}
