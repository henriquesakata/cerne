package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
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
// and a rollout with no turn of a known form triggers no transcript reminder.
func TestStopCheckCodexSilence(t *testing.T) {
	projDir, _, _ := setupProject(t)
	rollout := filepath.Join(t.TempDir(), "rollout-x.jsonl")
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

// cxRollout writes a rollout, as Codex spells it, with one prompt of the person
// and the completed items, and returns its path (never the real ~/.codex).
func cxRollout(t *testing.T, items ...map[string]any) string {
	t.Helper()
	var lines []string
	for _, item := range append([]map[string]any{{"type": "UserMessage"}}, items...) {
		b, err := json.Marshal(map[string]any{"timestamp": "2026-12-22T10:00:00.000Z", "type": "event_msg",
			"payload": map[string]any{"type": "item_completed", "thread_id": "thread", "turn_id": "turn", "item": item}})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	p := filepath.Join(t.TempDir(), "rollout-2026-12-22T10-00-00-thread.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func cxShell(status, command string) map[string]any {
	return map[string]any{"type": "CommandExecution", "command": []string{"/bin/zsh", "-lc", command}, "status": status, "source": "unified_exec_startup"}
}

func cxShells(n int) []map[string]any {
	var items []map[string]any
	for i := range n {
		items = append(items, cxShell("completed", fmt.Sprintf("echo %d", i)))
	}
	return items
}

func cxSearches() []map[string]any {
	var items []map[string]any
	for _, action := range []string{"search", "open_page", "search"} {
		items = append(items, map[string]any{"type": "WebSearch", "action": map[string]any{"type": action}})
	}
	return items
}

// F-0707 crit. 1, 7: an unbound Codex session whose turn made more than a
// lookup, or an edit, is told to open a work, once; stop_hook_active, a
// subagent, the setting off and a reminded session stay silent.
func TestStopWorkReminderCodex(t *testing.T) {
	projDir, _, _ := setupProject(t)
	const want = "has no work open"
	ro := cxRollout(t, cxShells(maxLookupCalls+1)...)

	if r := codexStop(t, projDir, "sess-a", ro, map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	if r := codexStop(t, projDir, "sess-a", ro, map[string]any{"agent_id": "sub"}); r != "" {
		t.Errorf("subagent stop: %q", r)
	}
	if r := codexStop(t, projDir, "sess-lookup", cxRollout(t, cxShells(maxLookupCalls)...), nil); r != "" {
		t.Errorf("a lookup was reminded: %q", r)
	}
	if r := codexStop(t, projDir, "sess-edit", cxRollout(t, map[string]any{"type": "FileChange", "status": "completed"}), nil); !strings.Contains(r, want) {
		t.Errorf("an edit turn was not reminded: %q", r)
	}
	// The stop_hook_active and subagent stops above spent nothing.
	if r := codexStop(t, projDir, "sess-a", ro, nil); !strings.Contains(r, want) || !strings.Contains(r, "cerne work start") {
		t.Fatalf("reminder lacks the work text: %q", r)
	}
	if r := codexStop(t, projDir, "sess-a", ro, nil); r != "" {
		t.Errorf("second stop of the session: %q", r)
	}
	offWorkReminder(t, projDir)
	if r := codexStop(t, projDir, "sess-off", ro, nil); r != "" {
		t.Errorf("work_reminder off: %q", r)
	}
}

// F-0707 crit. 2, 7: three web searches and no research recorded get the
// reminder once, in the one block it shares with the work reminder; a recorded
// research silences it, a failed one does not.
func TestStopResearchCodex(t *testing.T) {
	projDir, _, _ := setupProject(t)
	const want = "recorded no research"
	record := `cerne research new "Q" --file r.md`
	failed := cxRollout(t, append(cxSearches(), cxShell("failed", record))...)

	if r := codexStop(t, projDir, "sess-r", failed, map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	if r := codexStop(t, projDir, "sess-sub", failed, map[string]any{"agent_id": "sub"}); r != "" {
		t.Errorf("subagent stop: %q", r)
	}
	for name, rec := range map[string]map[string]any{
		"shell": cxShell("completed", record),
		"mcp":   {"type": "McpToolCall", "server": "cerne", "tool": "research_new", "status": "completed"},
	} {
		if r := codexStop(t, projDir, "sess-"+name, cxRollout(t, append(cxSearches(), rec)...), nil); strings.Contains(r, want) {
			t.Errorf("%s: a recorded research was reminded: %q", name, r)
		}
	}
	r := codexStop(t, projDir, "sess-r", failed, nil)
	for _, part := range []string{want, "3 web searches/fetches", "has no work open"} {
		if strings.Count(r, part) != 1 {
			t.Errorf("reason lacks one %q:\n%s", part, r)
		}
	}
	if r := codexStop(t, projDir, "sess-r", failed, nil); r != "" {
		t.Errorf("second stop of the session: %q", r)
	}
	cfg, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(cfg, []byte("\n[hooks]\nresearch_reminder = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := codexStop(t, projDir, "sess-off", failed, nil); strings.Contains(r, want) {
		t.Errorf("research_reminder off: %q", r)
	}
}

// F-0707 crit. 3, 7: a session bound to an empty-log W- after minFindingCalls
// calls is told to log its findings, once per (session, W-), in the one block it
// shares with the closeout.
func TestStopFindingsCodex(t *testing.T) {
	projDir, repoDir := findingsProject(t, "sess-f")
	ro := cxRollout(t, cxShells(minFindingCalls)...)

	if r := codexStop(t, projDir, "sess-f", ro, map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	if r := codexStop(t, projDir, "sess-f", ro, map[string]any{"agent_id": "sub"}); r != "" {
		t.Errorf("subagent stop: %q", r)
	}
	r := codexStop(t, projDir, "sess-f", ro, nil)
	for _, want := range []string{"is still active as this turn ends", `cerne work log W-0001 "<finding>"`} {
		if strings.Count(r, want) != 1 {
			t.Errorf("reason lacks one %q:\n%s", want, r)
		}
	}
	if r := codexStop(t, projDir, "sess-f", ro, nil); r != "" {
		t.Errorf("second stop: %q", r)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-few", "W-0001"); err != nil {
		t.Fatal(err)
	}
	if r := codexStop(t, projDir, "sess-few", cxRollout(t, cxShells(minFindingCalls-1)...), nil); strings.Contains(r, "work log") {
		t.Errorf("below the threshold: %q", r)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-off", "W-0001"); err != nil {
		t.Fatal(err)
	}
	offWorkReminder(t, projDir)
	if r := codexStop(t, projDir, "sess-off", ro, nil); strings.Contains(r, "work log") {
		t.Errorf("work_reminder off: %q", r)
	}
}

// F-0707 crit. 6: a rollout that is missing, cut short or of another format
// ends in silence and exit 0 (N-0021).
func TestStopCheckCodexFailOpen(t *testing.T) {
	projDir, _, _ := setupProject(t)
	body, err := os.ReadFile(cxRollout(t, append(cxShells(6), cxSearches()...)...))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, "rollout-"+name+".jsonl")
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, p := range map[string]string{
		"missing":   filepath.Join(dir, "rollout-none.jsonl"),
		"truncated": write("cut", string(body[:len(body)-20])),
		"foreign":   write("foreign", `{"type":"user","message":{"content":"hi"}}`+"\n"),
		"garbage":   write("garbage", "not json\n\x00\x01\n"),
		"empty":     write("empty", ""),
	} {
		if r := codexStop(t, projDir, "sess-"+name, p, nil); r != "" {
			t.Errorf("%s: %q; want silence", name, r)
		}
	}
}
