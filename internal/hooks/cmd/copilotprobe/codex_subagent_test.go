package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// subagentBlock is the context a subagent of the scripted turn receives.
const subagentBlock = "cerne project rules (subagent context — the main-session rules do not reach subagents):\n- cerne is the documentation source of truth here.\n\nTHIS SESSION'S TASK: F-0004 — Demo [approved] (bound through W-0009)\nTask package: cerne context F-0004"

// fullChild is the rollout of a subagent that got everything.
func fullChild() *rolloutBuilder {
	b := &rolloutBuilder{}
	b.add("session_meta", map[string]any{"cli_version": "0.169.0", "id": "child-1", "parent_thread_id": "parent-1", "thread_source": "subagent"})
	b.msg("developer", subagentBlock)
	b.msg("user", childMarker+": repeat the cerne rules you were given")
	b.call("function_call", "exec_command", "arguments", `{"cmd":"sh -c 'echo CERNE_ACTOR=$CERNE_ACTOR'"}`, "k1", "Process exited with code 0\nOutput:\nCERNE_ACTOR=agent\n")
	b.msg("assistant", "child done")
	return b
}

func subagentCell(t *testing.T, surface string, o codexObs) hooks.ProbeCell {
	t.Helper()
	cells, _ := measureCodex(surface, o, "fx")
	return cells[capSubagents]
}

func withChild(c *rolloutBuilder) codexObs {
	o := fullObs()
	o.Child = c.bytes()
	return o
}

// F-0661 crit. 2: the cell is verified only by exactly one subagent-context
// message in the child's rollout that names the parent's work, the card and
// cerne context, a child shell marked as an agent, and nothing in the parent.
func TestCodexSubagentCellFromRollouts(t *testing.T) {
	for _, surface := range []string{"exec", "app-server"} {
		if c := subagentCell(t, surface, withChild(fullChild())); c.State != "verified" || c.Evidence != "fx/effects.json#"+capSubagents {
			t.Fatalf("%s full run = %+v, want verified", surface, c)
		}
	}
	_, eff := measureCodex("exec", withChild(fullChild()), "fx")
	if seen := eff[capSubagents].Seen; seen == "" || uuidRe.MatchString(seen) || strings.Contains(seen, "W-0009") {
		t.Errorf("seen = %q, want fixed text with no id", seen)
	}
	dup := fullChild().msg("developer", subagentBlock)
	leak := fullObs()
	leak.Rollout = append(leak.Rollout, []byte((&rolloutBuilder{}).msg("developer", subagentBlock).bytes())...)
	leak.Child = fullChild().bytes()
	mut := func(from, to string) codexObs {
		o := withChild(fullChild())
		o.Child = []byte(strings.ReplaceAll(string(o.Child), from, to))
		return o
	}
	cases := map[string]codexObs{
		"no block":         mut("cerne project rules (subagent context", "something else"),
		"block repeated":   withChild(dup),
		"other work":       mut("bound through W-0009", "bound through W-0002"),
		"no card":          mut("F-0004 — Demo", "F-0009 — Demo"),
		"no context line":  mut("cerne context F-0004", "cerne show F-0004"),
		"child not agent":  mut("CERNE_ACTOR=agent", "CERNE_ACTOR="),
		"leaked to parent": leak,
	}
	for name, o := range cases {
		if c := subagentCell(t, "exec", o); c.State != "failed" || !strings.Contains(c.Note, "exec") {
			t.Errorf("%s: %+v, want failed naming exec", name, c)
		}
	}
}

// F-0661 crit. 3: with no subagent in the run the cell is not_run with the
// manual step; hooks/list showing subagentStart never makes it verified.
func TestCodexSubagentCellNeverFromFiles(t *testing.T) {
	o := fullObs()
	o.Disc.Hooks = append(o.Disc.Hooks, codexHook{EventName: "subagentStart", Command: "cerne hook subagent-context", Source: "project", CurrentHash: "sha256:abc", TrustStatus: "untrusted"})
	c := subagentCell(t, "exec", o)
	if c.State != "not_run" || !strings.Contains(c.Note, "redo") || !strings.Contains(c.Note, "subagent context") {
		t.Errorf("run without a subagent = %+v, want not_run with the manual step", c)
	}
	if c := subagentCell(t, "cli", withChild(fullChild())); c.State != "not_run" {
		t.Errorf("cli = %+v, want not_run", c)
	}
}

func rolloutIDs(t *testing.T) {
	t.Helper()
	r := parseRollout(fullChild().bytes())
	if r.id != "child-1" || r.parent != "parent-1" || r.source != "subagent" {
		t.Fatalf("session_meta fields = %q %q %q", r.id, r.parent, r.source)
	}
}

func TestCodexRolloutSessionMeta(t *testing.T) { rolloutIDs(t) }

func req(t *testing.T, input []any, tools ...any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"input": input, "tools": tools})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func userMsg(text string) map[string]any {
	return map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": text}}}
}

// F-0661 crit. 2: after the edit steps the parent searches for the tool,
// spawns a subagent and waits for it; the child's requests, told by the
// marker in its task, have their own steps and never move the parent's.
func TestCodexEndpointSpawnsASubagent(t *testing.T) {
	e, err := newEndpoint(filepath.Join(t.TempDir(), "p.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	base := []any{map[string]any{"type": "custom", "name": "apply_patch"}, map[string]any{"type": "function", "name": "exec_command"}, map[string]any{"type": "tool_search"}}
	parent := []any{userMsg("Zorblax probe")}
	step := func(in []any, want ...string) string {
		t.Helper()
		code, body := post(t, e.url(), req(t, in, base...))
		if code != 200 {
			t.Fatalf("status %d: %s", code, body)
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Fatalf("response lacks %q: %s", w, body)
			}
		}
		return body
	}
	step(parent, "apply_patch")
	step(parent, "work start")
	step(parent, "apply_patch")
	step(parent, "tool_search_call")
	found := append(append([]any{}, parent...), map[string]any{"type": "tool_search_output", "call_id": "call_ts", "tools": []any{map[string]any{"type": "namespace", "name": "multi_agent_v1", "tools": []any{
		map[string]any{"type": "function", "name": "spawn_agent"}, map[string]any{"type": "function", "name": "wait_agent", "parameters": map[string]any{"properties": map[string]any{"targets": map[string]any{}}}}}}}})
	body := step(found, "spawn_agent", `"namespace":"multi_agent_v1"`, childMarker)
	_ = body
	spawned := append(append([]any{}, found...), map[string]any{"type": "function_call_output", "call_id": "call_spawn", "output": `{"agent_id":"child-1","nickname":"X"}`})
	step(spawned, "wait_agent", `"namespace":"multi_agent_v1"`, "child-1")

	// The child: its own steps, no effect on the parent's.
	child := []any{userMsg(childMarker + ": repeat the rules")}
	step(child, "CERNE_ACTOR")
	step(child, "child done")

	waited := append(append([]any{}, spawned...), map[string]any{"type": "function_call_output", "call_id": "call_wait", "output": `{"status":{}}`})
	if env := step(waited, "CERNE_ACTOR"); !strings.Contains(env, `"total_tokens":100000`) {
		t.Errorf("the env step does not force the compaction: %s", env)
	}
	step(waited, `"text":"done"`)
	// Codex compacts the history and asks again with a bare catalog: the script
	// is over, the model says done and spawns nothing more.
	step(parent, `"text":"done"`)
	step(parent, `"text":"done"`)
}

// F-0661 crit. 3: a catalog with neither spawn_agent nor tool_search skips the
// subagent steps, with no error.
func TestCodexEndpointWithoutSubagentTools(t *testing.T) {
	e, err := newEndpoint(filepath.Join(t.TempDir(), "p.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer e.close()
	tools := []any{map[string]any{"type": "custom", "name": "apply_patch"}, map[string]any{"type": "function", "name": "exec_command"}}
	for i, want := range []string{"apply_patch", "work start", "apply_patch", "CERNE_ACTOR", `"text":"done"`} {
		if code, body := post(t, e.url(), req(t, []any{userMsg("Zorblax probe")}, tools...)); code != 200 || !strings.Contains(body, want) {
			t.Fatalf("request %d: %d %s", i+1, code, body)
		}
	}
	if e.failure() != nil {
		t.Errorf("failure: %v", e.failure())
	}
}

// F-0661 crit. 2: the run's rollouts are told apart by session_meta: the main
// thread, its subagent, and anything else (a reviewer's thread) left out.
func TestCodexSplitRollouts(t *testing.T) {
	main := fullRollout()
	main.lines[0] = `{"type":"session_meta","payload":{"cli_version":"0.169.0","id":"parent-1","thread_source":"user"}}`
	other := &rolloutBuilder{}
	other.add("session_meta", map[string]any{"cli_version": "0.169.0", "id": "g-1", "parent_thread_id": "parent-1", "thread_source": "guardian"})
	p, c, err := splitRollouts([][]byte{fullChild().bytes(), other.bytes(), main.bytes()})
	if err != nil || string(p) != string(main.bytes()) || string(c) != string(fullChild().bytes()) {
		t.Fatalf("split = %v (parent ok %v, child ok %v)", err, string(p) == string(main.bytes()), string(c) == string(fullChild().bytes()))
	}
	if p, c, err := splitRollouts([][]byte{main.bytes()}); err != nil || len(p) == 0 || c != nil {
		t.Errorf("one rollout: %v, child %q", err, c)
	}
	if _, _, err := splitRollouts([][]byte{fullChild().bytes()}); err == nil {
		t.Error("a run with no main rollout must be an error")
	}
	if _, _, err := splitRollouts([][]byte{main.bytes(), main.bytes()}); err == nil {
		t.Error("two main rollouts must be an error")
	}
	if _, _, err := splitRollouts([][]byte{main.bytes(), fullChild().bytes(), fullChild().bytes()}); err == nil {
		t.Error("two subagents must be an error")
	}
}

// F-0661 crit. 2: the app-server announces turn/completed for the subagent's
// thread too; only the main thread's ends the probe's wait.
func TestCodexTurnCompletedIsOfTheMainThread(t *testing.T) {
	done := func(thread string) rpcMsg {
		return rpcMsg{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"` + thread + `","turn":{}}`)}
	}
	if !turnCompleted(done("main"), "main") {
		t.Error("the main thread's turn/completed was not taken")
	}
	if turnCompleted(done("child"), "main") {
		t.Error("a subagent's turn/completed ended the wait")
	}
	if turnCompleted(rpcMsg{Method: "turn/started", Params: json.RawMessage(`{"threadId":"main"}`)}, "main") {
		t.Error("another method counted")
	}
}
