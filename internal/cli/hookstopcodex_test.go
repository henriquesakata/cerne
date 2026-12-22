package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// codexStop runs the Stop hook as Codex 0.169.0 calls it (stop.command.input)
// and returns the reason it blocked with, "" when it said nothing. Codex
// refuses any field outside stop.command.output, so the envelope is exact.
func codexStop(t *testing.T, projDir, sess, rollout string, extra map[string]any) string {
	t.Helper()
	m := map[string]any{
		"session_id": sess, "turn_id": "turn-1", "cwd": projDir, "transcript_path": rollout,
		"hook_event_name": "Stop", "model": "probe", "permission_mode": "default",
		"stop_hook_active": false, "last_assistant_message": "done",
	}
	for k, v := range extra {
		m[k] = v
	}
	in, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	out, err := execCerneStdin(t, string(in), "hook", "stop-check", "--format", "codex")
	if err != nil {
		t.Fatalf("stop-check: %v\n%s", err, out)
	}
	if out == "" {
		return ""
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(out), &env); err != nil || len(env) != 2 || env["decision"] != "block" || env["reason"] == "" {
		t.Fatalf("not Codex's {decision, reason} envelope: %q (%v)", out, err)
	}
	return env["reason"]
}

// B-0145: open work blocks once, in Codex's envelope; the continuation and a
// subagent are never blocked, and neither spends the reminder.
func TestStopCheckCodexOpenWork(t *testing.T) {
	projDir, _, _ := boundWork(t, "sess-cx")
	if r := codexStop(t, projDir, "sess-cx", "", map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	if r := codexStop(t, projDir, "sess-cx", "", map[string]any{"agent_id": "child", "agent_type": "default"}); r != "" {
		t.Errorf("subagent: %q", r)
	}
	if r := codexStop(t, projDir, "sess-cx", "", nil); !strings.Contains(r, "cerne work done W-0001") {
		t.Fatalf("closeout missing: %q", r)
	}
	if r := codexStop(t, projDir, "sess-cx", "", nil); r != "" {
		t.Errorf("second stop: %q", r)
	}
}

// B-0145: a pending channel message continues the turn.
func TestStopCheckCodexChannel(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	a := startBoundWork(t, projDir, repoDir, "sess-a", "Mexer no servidor")
	b := startBoundWork(t, projDir, repoDir, "sess-b", "Revisar a interface")
	codexStop(t, projDir, "sess-a", "", nil) // spend the closeout
	seedChannel(t, repoDir, b, a+" segura o rooms.go")
	if r := codexStop(t, projDir, "sess-a", "", nil); !strings.Contains(r, "cerne msg ack 1") {
		t.Fatalf("channel message missing: %q", r)
	}
}

// B-0145: a compaction with no handoff since asks for one.
func TestStopCheckCodexCompaction(t *testing.T) {
	projDir, cacheDir, _ := boundWork(t, "sess-cc")
	codexStop(t, projDir, "sess-cc", "", nil) // spend the plain closeout
	writeCompactions(t, cacheDir, "sess-cc", time.Now().UTC().Add(-time.Minute))
	if r := codexStop(t, projDir, "sess-cc", "", nil); !strings.Contains(r, stopHandoffLine) {
		t.Fatalf("handoff line missing: %q", r)
	}
}

// B-0145: nothing to say prints nothing, malformed input included (N-0021),
// and a Codex rollout triggers none of the transcript reminders.
func TestStopCheckCodexSilence(t *testing.T) {
	projDir, _, _ := setupProject(t)
	rollout := filepath.Join(t.TempDir(), "rollout.jsonl")
	line := `{"type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{}","call_id":"c"}}` + "\n"
	if err := os.WriteFile(rollout, []byte(strings.Repeat(line, minFindingCalls)), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := codexStop(t, projDir, "sess-none", rollout, nil); r != "" {
		t.Errorf("nothing open: %q", r)
	}
	out, err := execCerneStdin(t, "garbage{", "hook", "stop-check", "--format", "codex")
	if err != nil || out != "" {
		t.Errorf("malformed: %q, %v", out, err)
	}
}
