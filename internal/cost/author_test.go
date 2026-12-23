package cost

import (
	"encoding/json"
	"testing"
	"time"
)

// tline is one synthetic transcript line for AuthorModel: an assistant message
// (optionally carrying a tool_use) or, with result set, the user line
// answering tool_use id.
type tline struct {
	ts     time.Time
	agent  string // subagent id; "" on the main thread
	model  string
	effort string // top-level effort of the line (B-0024); "" omits it
	id     string // tool_use id
	cmd    string // command of the tool_use; "" for a message without one
	tool   string // tool name; "" means Bash
	result bool   // the tool_result for id instead of an assistant message
	stop   string // stop_reason of the assistant message
	prompt string // a user line with this text instead
}

func (l tline) json(sess string) string {
	o := map[string]any{"timestamp": l.ts.Format(time.RFC3339Nano), "sessionId": sess}
	if l.agent != "" {
		o["isSidechain"], o["agentId"] = true, l.agent
	}
	if l.effort != "" {
		o["effort"] = l.effort
	}
	if l.prompt != "" {
		o["type"] = "user"
		o["message"] = map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": l.prompt}}}
	} else if l.result {
		o["type"] = "user"
		o["message"] = map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": l.id, "content": "ok"}}}
	} else {
		content := []any{map[string]any{"type": "text", "text": "thinking about it"}}
		if l.cmd != "" {
			tool := l.tool
			if tool == "" {
				tool = "Bash"
			}
			content = []any{map[string]any{"type": "tool_use", "id": l.id, "name": tool, "input": map[string]any{"command": l.cmd}}}
		}
		o["type"] = "assistant"
		o["message"] = map[string]any{"id": "msg-" + l.id, "model": l.model, "role": "assistant",
			"content": content, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1}}
		if l.stop != "" {
			o["message"].(map[string]any)["stop_reason"] = l.stop
		}
	}
	raw, _ := json.Marshal(o)
	return string(raw)
}

// writeTranscript writes sess's main file and its subagent files from lines.
func writeTranscript(t *testing.T, root, sess string, lines ...tline) {
	t.Helper()
	byFile := map[string][]string{}
	for _, l := range lines {
		rel := "-tmp-p/" + sess + ".jsonl"
		if l.agent != "" {
			rel = "-tmp-p/" + sess + "/subagents/agent-" + l.agent + ".jsonl"
		}
		byFile[rel] = append(byFile[rel], l.json(sess))
	}
	for rel, ls := range byFile {
		writeLines(t, root, rel, ls...)
	}
}

// TestAuthorModel (F-0375 crit. 2, 3): the model is the one of the assistant
// whose Bash tool_use running this cerne invocation has no tool_result yet —
// in the main file or a subagent's; two such pending calls with different
// models are ambiguous ("" but found); none pending falls back to the model
// the files in use agree on (B-0160); no transcript is not found.
func TestAuthorModel(t *testing.T) {
	const sess = "s-author"
	push := []string{"push"}
	cases := []struct {
		name      string
		lines     []tline
		inv       []string
		wantModel string
		wantFound bool
	}{
		{"main session, pending push", []tline{
			{ts: at(0), model: "claude-sonnet-5", id: "t0", cmd: "cerne pull"},
			{ts: at(1), id: "t0", result: true},
			{ts: at(2), model: "claude-opus-5-5", id: "t1", cmd: "cd /w && cerne push 2>&1 | tail -3"},
		}, push, "claude-opus-5-5", true},
		{"subagent pending, main thread waits on its Agent call", []tline{
			{ts: at(0), model: "claude-opus-5-5", id: "a1", cmd: "cerne push for me", tool: "Agent"},
			{ts: at(1), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cerne feature spec F-0001 --file s.md"},
		}, []string{"feature", "spec"}, "claude-sonnet-5", true},
		{"answered call is not the running one", []tline{
			{ts: at(0), agent: "old", model: "claude-haiku-5", id: "o1", cmd: "cerne push"},
			{ts: at(1), agent: "old", id: "o1", result: true},
			{ts: at(2), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "/usr/local/bin/cerne push"},
		}, push, "claude-sonnet-5", true},
		{"two subagents pending with different models: ambiguous", []tline{
			{ts: at(0), agent: "dev1", model: "claude-sonnet-5", id: "d1", cmd: "cerne push"},
			{ts: at(1), agent: "dev2", model: "claude-opus-5-5", id: "d2", cmd: "cerne push"},
		}, push, "", true},
		{"two pending with the same model agree", []tline{
			{ts: at(0), agent: "dev1", model: "claude-sonnet-5", id: "d1", cmd: "cerne push"},
			{ts: at(1), agent: "dev2", model: "claude-sonnet-5", id: "d2", cmd: "cerne sync;cerne push"},
		}, push, "claude-sonnet-5", true},
		{"another verb is not this invocation: two models in use, unknown", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cerne pull"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "", true},
		{"a longer verb does not match a prefix", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cerne pushx"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "", true},
		{"no transcript for the session", nil, push, "", false},
		// Critic round 1, item 2: the verb words skip cerne's flags and their
		// values on both sides; only a call that starts a command segment
		// counts; no verb words match nothing.
		{"global flags and their values are skipped", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cerne --dir /q push --dry-run"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, []string{"--dir", "/p", "push"}, "claude-sonnet-5", true},
		{"a quoted mention is not a call", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: `git commit -m "fix: cerne push now records"`},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "", true},
		{"an argument of another command is not a call", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "echo cerne push"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "", true},
		{"env and VAR= prefixes still start the call", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cd /w && (FOO=1 env BAR=2 ./bin/cerne push)"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "claude-sonnet-5", true},
		// B-0038: a heredoc body is stdin, not a call; cerne.exe is the binary.
		{"a heredoc body is no call", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cat <<EOF\ncerne push\nEOF"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "", true},
		{"cerne.exe is a call", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cerne.exe push"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, push, "claude-sonnet-5", true},
		{"no verb words match nothing", []tline{
			{ts: at(0), agent: "dev", model: "claude-sonnet-5", id: "d1", cmd: "cerne push"},
			{ts: at(1), model: "claude-opus-5-5", id: "m1"},
		}, []string{"--verbose"}, "", true},
	}
	// A request blob repeats the running call with no model and another type:
	// neither a pending call nor the last message.
	blob := `{"type":"api-request-blob","sessionId":"s-author","message":{"role":"assistant","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"cerne push"}}]}}`
	t.Run("a request blob is not a message", func(t *testing.T) {
		root := t.TempDir()
		writeLines(t, root, "-tmp-p/"+sess+".jsonl",
			tline{ts: at(0), model: "claude-opus-5-5", id: "m1"}.json(sess), blob)
		if model, _, found := AuthorModel([]string{root}, sess, push); model != "claude-opus-5-5" || !found {
			t.Fatalf("AuthorModel = (%q, %v), want the last real message's model", model, found)
		}
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTranscript(t, root, sess, tc.lines...)
			writeTranscript(t, root, "other-session", tline{ts: at(9), model: "claude-haiku-5", id: "x", cmd: "cerne push"})
			model, _, found := AuthorModel([]string{root}, sess, tc.inv)
			if model != tc.wantModel || found != tc.wantFound {
				t.Fatalf("AuthorModel = (%q, %v), want (%q, %v)", model, found, tc.wantModel, tc.wantFound)
			}
		})
	}
}

// B-0160: a wrapper in front of cerne still runs it, so the wrapped call is
// the running one; a mention behind a wrapper stays a mention.
func TestRunsThroughWrapper(t *testing.T) {
	push := []string{"push"}
	for _, w := range []string{"rtk proxy ", "rtk ", "time ", "nice ", "command ", "env FOO=1 ", `A="x y" time `, "rtk proxy /opt/homebrew/bin/"} {
		if c := "cd /w && " + w + "cerne push 2>&1 | tail -3"; !Runs(c, push) {
			t.Errorf("%q: not seen as a call", c)
		}
	}
	for _, c := range []string{"echo rtk proxy cerne push", "rtk grep cerne push", "command -v cerne push", "proxy cerne push", "time rtk proxy echo cerne push", "env cerne-x push"} {
		if Runs(c, push) {
			t.Errorf("%q: a mention read as a call", c)
		}
	}
}

// B-0160: with no pending call found, the last message of the files in use is
// the author only when they agree; else unknown, never a guess (F-0375).
func TestAuthorModelWithoutAPendingCall(t *testing.T) {
	const sess = "s-fallback"
	main := tline{ts: at(0), model: "claude-opus-5-5", effort: "high", id: "m1"}
	dev := tline{ts: at(1), agent: "dev", model: "claude-sonnet-5", effort: "medium", id: "d1"}
	ended := dev
	ended.stop = "end_turn"
	mainEnded := main
	mainEnded.stop = "end_turn"
	sameModel := dev
	sameModel.model = "claude-opus-5-5"
	cases := []struct {
		name                  string
		lines                 []tline
		wantModel, wantEffort string
	}{
		{"a working subagent on another model", []tline{main, dev}, "", ""},
		{"a background subagent beside an idle main thread", []tline{mainEnded, dev}, "", ""},
		{"a finished subagent is not in use", []tline{main, ended}, "claude-opus-5-5", "high"},
		{"an interrupted subagent is not in use", []tline{main, dev,
			{ts: at(2), agent: "dev", prompt: "[Request interrupted by user]"}}, "claude-opus-5-5", "high"},
		{"a resumed subagent is in use again", []tline{main, ended,
			{ts: at(2), agent: "dev", prompt: "one more thing"}}, "", ""},
		{"same model, different efforts", []tline{main, sameModel}, "claude-opus-5-5", ""},
		{"no message of the main thread", []tline{dev}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTranscript(t, root, sess, tc.lines...)
			model, effort, found := AuthorModel([]string{root}, sess, []string{"push"})
			if model != tc.wantModel || effort != tc.wantEffort || !found {
				t.Fatalf("AuthorModel = (%q, %q, %v), want (%q, %q, true)", model, effort, found, tc.wantModel, tc.wantEffort)
			}
		})
	}
}

// TestAuthorEffort (F-0670 crit. 2): the effort comes from the same line as
// the model; pending calls that disagree on it give "", never a guess.
func TestAuthorEffort(t *testing.T) {
	const sess = "s-effort"
	push := []string{"push"}
	cases := []struct {
		name       string
		lines      []tline
		wantModel  string
		wantEffort string
	}{
		{"pending call carries its line's effort", []tline{
			{ts: at(0), model: "claude-opus-5-5", effort: "high", id: "t1", cmd: "cerne push"},
		}, "claude-opus-5-5", "high"},
		{"same model, different efforts: model, no effort", []tline{
			{ts: at(0), agent: "a", model: "claude-opus-5-5", effort: "high", id: "d1", cmd: "cerne push"},
			{ts: at(1), agent: "b", model: "claude-opus-5-5", effort: "low", id: "d2", cmd: "cerne push"},
		}, "claude-opus-5-5", ""},
		{"different models: nothing", []tline{
			{ts: at(0), agent: "a", model: "claude-opus-5-5", effort: "high", id: "d1", cmd: "cerne push"},
			{ts: at(1), agent: "b", model: "claude-sonnet-5", effort: "high", id: "d2", cmd: "cerne push"},
		}, "", ""},
		{"no pending call: the last message's effort", []tline{
			{ts: at(0), model: "claude-opus-5-5", effort: "low", id: "m1"},
			{ts: at(1), model: "claude-opus-5-5", effort: "medium", id: "m2"},
		}, "claude-opus-5-5", "medium"},
		{"a line without effort gives empty", []tline{
			{ts: at(0), model: "claude-opus-5-5", id: "t1", cmd: "cerne push"},
		}, "claude-opus-5-5", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTranscript(t, root, sess, tc.lines...)
			model, effort, found := AuthorModel([]string{root}, sess, push)
			if model != tc.wantModel || effort != tc.wantEffort || !found {
				t.Fatalf("AuthorModel = (%q, %q, %v), want (%q, %q, true)", model, effort, found, tc.wantModel, tc.wantEffort)
			}
		})
	}
}
