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
	"github.com/henriquesakata/cerne/internal/cost"
)

// offWorkReminder turns hooks.work_reminder off in the project, for the tests
// of the other stop reminders: their transcripts carry tool calls in sessions
// bound to nothing, which this reminder would answer too.
func offWorkReminder(t *testing.T, projDir string) {
	t.Helper()
	cfg, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(cfg, []byte("\n[hooks]\nwork_reminder = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0614 crit. 8: an unbound session whose turn made a tool call is told to
// open a work now and close it with work done; once per session.
// F-0648 crit. 9: unchanged for Claude Code.
// F-0707 crit. 10: unchanged for Claude Code.
func TestHookStopCheckRemindsToOpenAWork(t *testing.T) {
	projDir, _, _ := setupProject(t)
	tr := stopTranscript(t, readCalls(maxLookupCalls+1), nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-work", projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	var env stopContext
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.HookSpecificOutput.HookEventName != "Stop" {
		t.Fatalf("not a Stop envelope: %q, %v", out, err)
	}
	for _, want := range []string{`cerne work start "<summary of what was done>"`, "cerne work done"} {
		if !strings.Contains(env.HookSpecificOutput.AdditionalContext, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	out, err = execCerneStdin(t, stopWithTranscript(t, "sess-work", projDir, tr), "hook", "stop-check")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("second stop of the session = %q, %v; want silence", out, err)
	}
}

// readCalls is n Read tool calls, ids r0, r1, …
func readCalls(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, webCall(fmt.Sprintf("r%d", i), "Read"))
	}
	return out
}

func stopSilent(t *testing.T, sess, projDir, tr string) bool {
	t.Helper()
	out, err := execCerneStdin(t, stopWithTranscript(t, sess, projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	return strings.TrimSpace(out) == ""
}

// F-0646 crit. 1: a turn of up to maxLookupCalls calls and no edit ends with no
// reminder and no marker.
func TestHookStopCheckQuickLookupIsSilent(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	tr := stopTranscript(t, readCalls(maxLookupCalls), nil)
	if !stopSilent(t, "sess-lookup", projDir, tr) {
		t.Fatal("a quick lookup got the work reminder")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repoDir), stopWorkSubdir, "sess-lookup")); err == nil {
		t.Error("the quiet turn wrote the stop-work marker")
	}
}

// F-0646 crit. 2: the quiet turn does not spend the session's reminder.
func TestHookStopCheckRemindsAfterAQuietLookup(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if !stopSilent(t, "sess-after", projDir, stopTranscript(t, readCalls(maxLookupCalls), nil)) {
		t.Fatal("first turn: want silence")
	}
	if stopSilent(t, "sess-after", projDir, stopTranscript(t, readCalls(maxLookupCalls+1), nil)) {
		t.Fatal("second turn, over the limit: want the reminder")
	}
	if !stopSilent(t, "sess-after", projDir, stopTranscript(t, readCalls(maxLookupCalls+1), nil)) {
		t.Fatal("third turn: want silence, the session was reminded")
	}
}

// F-0646 crit. 3: one edit makes the turn a task.
func TestHookStopCheckRemindsOnAnEdit(t *testing.T) {
	projDir, _, _ := setupProject(t)
	if stopSilent(t, "sess-edit", projDir, stopTranscript(t, []string{webCall("e1", "Edit")}, nil)) {
		t.Fatal("a turn with an edit got no reminder")
	}
}

// F-0646 crit. 4: a subagent's edit, started in the turn, is the turn's.
func TestHookStopCheckCountsSubagentEdits(t *testing.T) {
	projDir, _, _ := setupProject(t)
	tr := stopTranscript(t, []string{webCall("a1", "Agent")}, []string{webCall("s1", "Edit")})
	if stopSilent(t, "sess-subedit", projDir, tr) {
		t.Fatal("a subagent edit got no reminder")
	}
}

// F-0646 crit. 5: the quiet turn records nothing: no bind in the ledger.
func TestHookStopCheckQuickLookupCost(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if !stopSilent(t, "sess-cost", projDir, stopTranscript(t, readCalls(1), nil)) {
		t.Fatal("want silence")
	}
	binds, err := cost.ReadBinds(filepath.Dir(repoDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range binds {
		if b.Session == "sess-cost" {
			t.Errorf("the quiet turn left a bind: %+v", b)
		}
	}
}

// F-0614 crit. 8: no reminder with a binding, with no tool call in the turn,
// on our own continuation, with the key off, without a project or a transcript.
func TestHookStopCheckWorkReminderSilence(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-bound", "W-0001"); err != nil {
		t.Fatal(err)
	}
	withTool := stopTranscript(t, []string{webCall("a", "Read")}, nil)
	noTool := stopTranscript(t, []string{stopLine("assistant", "só texto")}, nil)

	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-bound", projDir, withTool), "hook", "stop-check")
	if err != nil || strings.Contains(out, "work start") {
		t.Errorf("bound session: %q, %v; want the closeout only", out, err)
	}
	if out, err := execCerneStdin(t, stopWithTranscript(t, "sess-notool", projDir, noTool), "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("no tool call: %q, %v", out, err)
	}
	active := strings.Replace(stopWithTranscript(t, "sess-active", projDir, withTool), `"session_id"`, `"stop_hook_active":true,"session_id"`, 1)
	if out, err := execCerneStdin(t, active, "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("stop_hook_active: %q, %v", out, err)
	}
	for name, tr := range map[string]string{"no transcript": filepath.Join(t.TempDir(), "gone.jsonl"), "empty path": ""} {
		if out, err := execCerneStdin(t, stopWithTranscript(t, "sess-"+strings.ReplaceAll(name, " ", "-"), projDir, tr), "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
			t.Errorf("%s: %q, %v", name, out, err)
		}
	}
	if out, err := execCerneStdin(t, stopWithTranscript(t, "sess-noproj", t.TempDir(), withTool), "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("no project: %q, %v", out, err)
	}
	offWorkReminder(t, projDir)
	if out, err := execCerneStdin(t, stopWithTranscript(t, "sess-off", projDir, withTool), "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("key off: %q, %v", out, err)
	}
}

// F-0614 crit. 9: a work opened after the reminder claims the turn: it gets the
// tokens since the last human prompt, not only the ones after the bind.
func TestWorkOpenedAfterTheReminderClaimsTheTurn(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	root := t.TempDir()
	now := time.Now().UTC().Add(-time.Hour)
	assistant := func(i int, in int64) string {
		raw, _ := json.Marshal(map[string]any{"type": "assistant", "timestamp": now.Add(time.Duration(i) * time.Minute).Format(time.RFC3339Nano), "sessionId": "sess-claim",
			"requestId": "r" + string(rune('a'+i)),
			"message":   map[string]any{"id": "m" + string(rune('a'+i)), "model": "claude-opus-5-5", "usage": map[string]any{"input_tokens": in}, "content": []any{map[string]any{"type": "tool_use", "id": "t" + string(rune('a'+i)), "name": "Read", "input": map[string]any{}}}}})
		return string(raw)
	}
	user, _ := json.Marshal(map[string]any{"type": "user", "timestamp": now.Add(time.Minute).Format(time.RFC3339Nano), "sessionId": "sess-claim", "message": map[string]any{"role": "user", "content": "pesquise X"}})
	// Three calls: above maxLookupCalls, so the turn is not a quick lookup (F-0646).
	lines := []string{assistant(0, 1), string(user), assistant(2, 10), assistant(3, 100), assistant(4, 1000)}
	path := filepath.Join(root, "projects", "-tmp-p", "sess-claim.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-claim", projDir, path), "hook", "stop-check")
	if err != nil || !strings.Contains(out, "cerne work start") {
		t.Fatalf("no reminder: %q, %v", out, err)
	}
	// The real path: the agent runs `work start`, and the installed PostToolUse
	// hook binds the session from that Bash call.
	t.Setenv("CLAUDECODE", "1")
	started, err := execCerne(t, "work", "start", "Pesquisar X", "--dir", projDir)
	if err != nil {
		t.Fatalf("work start: %v\n%s", err, started)
	}
	payload := hookJSON(t, "sess-claim", projDir, "Bash", map[string]any{"command": `cerne work start "Pesquisar X"`}, map[string]any{"stdout": started})
	if o, err := execCerneStdin(t, payload, "hook", "bind-work"); err != nil {
		t.Fatalf("bind-work: %v\n%s", err, o)
	}
	if id, ok, err := app.CurrentBinding(filepath.Dir(repoDir), repoDir, "sess-claim", ""); err != nil || !ok || id != "W-0001" {
		t.Fatalf("binding = (%q, %v, %v), want W-0001", id, ok, err)
	}
	r, err := cost.Compute(cost.Inputs{CacheDir: filepath.Dir(repoDir), RepoDir: repoDir, Roots: []string{root}}, "W-0001")
	if err != nil {
		t.Fatal(err)
	}
	if r.Counters.Input != 1110 {
		t.Fatalf("W-0001 input tokens = %d, want 1110 (the replies since the prompt, not the one before it)", r.Counters.Input)
	}
}

// F-0614 crit. 8: a session that already opened a work (and closed it) knows
// the flow: its turn with tool calls gets no reminder.
func TestHookStopCheckWorkReminderSilentAfterAClosedWork(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if out, err := execCerne(t, "work", "start", "Investigar", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSessionAgent(filepath.Dir(repoDir), "sess-closed", "", cost.HarnessClaudeCode, "W-0001"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "work", "done", "W-0001", "--dir", projDir); err != nil {
		t.Fatalf("work done: %v\n%s", err, out)
	}
	tr := stopTranscript(t, []string{webCall("a", "Read")}, nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-closed", projDir, tr), "hook", "stop-check")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("closed work: %q, %v; want silence", out, err)
	}
}

// B-0127: a prompt typed in the desktop app carries origin.kind "human"; it
// opens the turn, so a 1-call lookup after a long turn is quiet.
func TestHookStopCheckDesktopPromptLookupIsSilent(t *testing.T) {
	projDir, _, _ := setupProject(t)
	prompt := strings.TrimSuffix(stopLine("user", "e agora?"), "}") + `,"origin":{"kind":"human"}}`
	lines := append(readCalls(maxLookupCalls+3), prompt, webCall("last", "Read"))
	if !stopSilent(t, "sess-desktop", projDir, stopTranscript(t, lines, nil)) {
		t.Fatal("a 1-call desktop turn got the work reminder")
	}
}

// F-0809 crit. 7: in a knowledge project only a turn that edited a file is
// told to open a work; elsewhere the number of calls still is enough.
func TestHookStopCheckWorkReminderKnowledge(t *testing.T) {
	projDir, _, _ := setupProject(t)
	markKnowledge(t, projDir)
	if !stopSilent(t, "sess-kb", projDir, stopTranscript(t, readCalls(maxLookupCalls+6), nil)) {
		t.Error("a knowledge turn with no edit got the work reminder")
	}
	if stopSilent(t, "sess-kb", projDir, stopTranscript(t, []string{webCall("e1", "Edit")}, nil)) {
		t.Error("a knowledge turn with an edit got no reminder")
	}
}
