package cost

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const editChild = "019b0000-0000-7000-8000-00000000edc1"

func editAt(minute int) time.Time { return time.Date(2026, 12, 28, 10, minute, 0, 0, time.UTC) }

// writeEvents writes one JSON line per value at path.
func writeEvents(t *testing.T, path string, values ...any) string {
	t.Helper()
	var body []byte
	for _, v := range values {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		body = append(append(body, b...), '\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// editCall is one edit of a made-up session: a file, a minute, whether it failed.
type editCall struct {
	path   string
	minute int
	failed bool
}

type obj = map[string]any

func claudeEditLines(tool string, i int, c editCall) []any {
	id := tool + "_" + string(rune('a'+i))
	key := "file_path"
	if tool == "NotebookEdit" {
		key = "notebook_path"
	}
	return []any{
		obj{"type": "assistant", "timestamp": editAt(c.minute), "message": obj{"content": []any{obj{"type": "tool_use", "id": id, "name": tool, "input": obj{key: c.path}}}}},
		obj{"type": "user", "timestamp": editAt(c.minute), "message": obj{"content": []any{obj{"type": "tool_result", "tool_use_id": id, "is_error": c.failed}}}},
	}
}

// editTranscripts writes the calls as each harness spells them and returns the
// transcript path of each.
var editTranscripts = map[string]func(t *testing.T, calls []editCall) string{
	"claude": func(t *testing.T, calls []editCall) string {
		lines := []any{obj{"type": "user", "timestamp": editAt(0), "message": obj{"content": "do it"}}}
		for i, c := range calls {
			lines = append(lines, claudeEditLines([]string{"Edit", "Write", "MultiEdit", "NotebookEdit"}[i%4], i, c)...)
		}
		// A later turn with no edit: the whole session is read.
		lines = append(lines, obj{"type": "user", "timestamp": editAt(59), "message": obj{"content": "and now?"}})
		return writeEvents(t, filepath.Join(t.TempDir(), "s.jsonl"), lines...)
	},
	"claude subagent": func(t *testing.T, calls []editCall) string {
		dir := t.TempDir()
		var lines []any
		for i, c := range calls {
			lines = append(lines, claudeEditLines("Edit", i, c)...)
		}
		writeEvents(t, filepath.Join(dir, "s", "subagents", "agent-1.jsonl"), lines...)
		return writeEvents(t, filepath.Join(dir, "s.jsonl"), obj{"type": "user", "timestamp": editAt(0), "message": obj{"content": "do it"}})
	},
	"codex": func(t *testing.T, calls []editCall) string {
		return writeEvents(t, filepath.Join(t.TempDir(), "rollout-2026-12-28T10-00-00-main.jsonl"), codexEditLines("main", calls)...)
	},
	"codex subagent": func(t *testing.T, calls []editCall) string {
		day := filepath.Join(t.TempDir(), "sessions", "2026", "12", "28")
		writeEvents(t, filepath.Join(day, "rollout-2026-12-28T10-00-00-"+editChild+".jsonl"), codexEditLines(editChild, calls)...)
		return writeEvents(t, filepath.Join(day, "rollout-2026-12-28T10-00-00-main.jsonl"),
			obj{"timestamp": editAt(0), "type": "event_msg", "payload": obj{"type": "item_completed", "thread_id": "main", "turn_id": "t1",
				"item": obj{"type": "SubAgentActivity", "kind": "started", "agent_thread_id": editChild}}})
	},
	"copilot": func(t *testing.T, calls []editCall) string {
		return writeEvents(t, filepath.Join(t.TempDir(), "events.jsonl"), copilotEditLines("", calls)...)
	},
	"copilot subagent": func(t *testing.T, calls []editCall) string {
		return writeEvents(t, filepath.Join(t.TempDir(), "events.jsonl"), copilotEditLines("sub", calls)...)
	},
}

func codexEditLines(thread string, calls []editCall) []any {
	var lines []any
	for _, c := range calls {
		status := "completed"
		if c.failed {
			status = "failed"
		}
		lines = append(lines, obj{"timestamp": editAt(c.minute), "type": "event_msg", "payload": obj{"type": "item_completed", "thread_id": thread, "turn_id": "t1",
			"item": obj{"type": "FileChange", "status": status, "changes": obj{c.path: obj{"type": "add", "content": "x\n"}}}}})
	}
	return lines
}

// copilotEditLines spells the calls with the three edit tools; apply_patch's
// arguments are the patch text itself.
func copilotEditLines(agent string, calls []editCall) []any {
	lines := []any{obj{"type": "session.start", "data": obj{}}}
	for i, c := range calls {
		id := "call_" + string(rune('a'+i))
		name, args := "create", any(obj{"path": c.path, "file_text": "x"})
		switch i % 3 {
		case 1:
			name, args = "edit", obj{"path": c.path, "old_str": "a", "new_str": "b"}
		case 2:
			name, args = "apply_patch", "*** Begin Patch\n*** Update File: "+c.path+"\n@@\n-a\n+b\n*** End Patch\n"
		}
		lines = append(lines,
			obj{"type": "assistant.message", "timestamp": editAt(c.minute), "agentId": agent, "data": obj{"toolRequests": []any{obj{"toolCallId": id, "name": name, "arguments": args}}}},
			obj{"type": "tool.execution_complete", "timestamp": editAt(c.minute), "agentId": agent, "data": obj{"toolCallId": id, "success": !c.failed}})
	}
	return lines
}

// F-0771 crit. 4
func TestLastProjectEdit(t *testing.T) {
	proj := t.TempDir()
	in := func(rel string) string { return filepath.Join(proj, filepath.FromSlash(rel)) }
	outside := filepath.Join(t.TempDir(), "other.go")
	calls := []editCall{
		{path: in("a.go"), minute: 1},
		{path: in("pkg/b.go"), minute: 7},
		{path: in("c.go"), minute: 5},
		{path: in("d.go"), minute: 3},
		{path: in(".docs/current/result.md"), minute: 20},
		{path: outside, minute: 21},
		{path: in(".claude/worktrees/w1/.docs/current/result.md"), minute: 23},
		{path: in("failed.go"), minute: 22, failed: true},
	}
	for name, write := range editTranscripts {
		t.Run(name, func(t *testing.T) {
			got, err := LastProjectEdit(write(t, calls), proj)
			if err != nil || !got.Equal(editAt(7)) {
				t.Errorf("last edit = %v, %v; want %v", got, err, editAt(7))
			}
			got, err = LastProjectEdit(write(t, calls[4:]), proj)
			if err != nil || !got.IsZero() {
				t.Errorf("no project edit: got %v, %v", got, err)
			}
		})
	}
}

// F-0771 crit. 4: a patch names several files; one of the project is enough.
func TestLastProjectEditReadsEveryPatchedFile(t *testing.T) {
	proj := t.TempDir()
	patch := "*** Begin Patch\n*** Update File: .docs/n.md\n@@\n-a\n+b\n*** Update File: ../x.go\n*** Move to: internal/y.go\n@@\n-a\n+b\n*** End Patch\n"
	p := writeEvents(t, filepath.Join(t.TempDir(), "events.jsonl"),
		obj{"type": "assistant.message", "timestamp": editAt(4), "data": obj{"toolRequests": []any{obj{"toolCallId": "p", "name": "apply_patch", "arguments": patch}}}})
	got, err := LastProjectEdit(p, proj)
	if err != nil || !got.Equal(editAt(4)) {
		t.Errorf("last edit = %v, %v; want %v", got, err, editAt(4))
	}
}

// F-0771 crit. 5
func TestLastProjectEditUnreadable(t *testing.T) {
	for _, name := range []string{"gone.jsonl", "events.jsonl", "rollout-gone.jsonl"} {
		if _, err := LastProjectEdit(filepath.Join(t.TempDir(), name), t.TempDir()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
