package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// stopLine is one transcript line for the stop-check research tests.
func stopLine(typ string, content any) string {
	b, _ := json.Marshal(map[string]any{
		"type": typ, "timestamp": "2026-12-03T10:00:00.000Z",
		"message": map[string]any{"role": typ, "content": content},
	})
	return string(b)
}

func webCall(id, name string) string {
	return stopLine("assistant", []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{"query": "x"}}})
}

// stopTranscript writes a Claude Code transcript with a user message followed
// by lines, and one subagent transcript with subLines; returns its path.
func stopTranscript(t *testing.T, lines, subLines []string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sess-web.jsonl")
	body := strings.Join(append([]string{stopLine("user", "pesquise")}, lines...), "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if subLines != nil {
		sub := filepath.Join(dir, "sess-web", "subagents")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "agent-1.jsonl"), []byte(strings.Join(subLines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func stopWithTranscript(t *testing.T, sess, cwd, transcript string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"session_id": sess, "cwd": cwd, "transcript_path": transcript, "hook_event_name": "Stop"})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// F-0548 crit. 12: a turn with 3 or more web calls (a subagent's included) and
// no research recorded gets one reminder, with the command and the flags, and
// in the documents' language for the sections.
// F-0648 crit. 9: unchanged for Claude Code.
// F-0707 crit. 10: unchanged for Claude Code.
func TestHookStopCheckRemindsToRecordResearch(t *testing.T) {
	projDir, _, _ := setupProject(t)
	tr := stopTranscript(t, []string{webCall("a", "WebSearch"), webCall("b", "WebFetch")}, []string{webCall("c", "WebSearch")})
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-web", projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	for _, want := range []string{"additionalContext", `"Stop"`, "3 web searches/fetches", "cerne research new", "--sources", "--follows", "Método", "Achados", "Lacunas"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Once per session: the same turn's next stop says nothing.
	out, err = execCerneStdin(t, stopWithTranscript(t, "sess-web", projDir, tr), "hook", "stop-check")
	if err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("second stop of the session = %q, %v; want silence", out, err)
	}
}

// F-0548 crit. 15: with hooks.research_reminder off in the project the same
// transcript gets no reminder, and the closeout that is due still goes out.
func TestHookStopCheckResearchReminderOff(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cfg, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(cfg, []byte("\n[hooks]\nresearch_reminder = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "work", "start", "Investigar", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-off", "W-0001"); err != nil {
		t.Fatal(err)
	}
	tr := stopTranscript(t, []string{webCall("a", "WebSearch"), webCall("b", "WebSearch"), webCall("c", "WebFetch")}, nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-off", projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "W-0001") || strings.Contains(out, "research new") {
		t.Fatalf("want the closeout and no research reminder:\n%s", out)
	}
}

// F-0548 crit. 12: two calls, a research recorded in the turn (CLI or MCP),
// and a transcript that is not there or not readable all stay silent.
func TestHookStopCheckResearchSilence(t *testing.T) {
	projDir, _, _ := setupProject(t)
	offWorkReminder(t, projDir) // F-0614: these unbound sessions made tool calls
	recorded := stopLine("assistant", []any{map[string]any{"type": "tool_use", "id": "r", "name": "Bash", "input": map[string]any{"command": "cerne research new \"q\" --file b.md"}}})
	mcp := stopLine("assistant", []any{map[string]any{"type": "tool_use", "id": "m", "name": "mcp__cerne__research_new", "input": map[string]any{"question": "q"}}})
	three := []string{webCall("a", "WebSearch"), webCall("b", "WebSearch"), webCall("c", "WebFetch")}
	for name, tr := range map[string]string{
		"two calls":        stopTranscript(t, three[:2], nil),
		"recorded by CLI":  stopTranscript(t, append(append([]string{}, three...), recorded), nil),
		"recorded by MCP":  stopTranscript(t, append(append([]string{}, three...), mcp), nil),
		"no transcript":    filepath.Join(t.TempDir(), "gone.jsonl"),
		"empty path":       "",
		"garbage in file":  stopTranscriptRaw(t, "not json\n{{{\n"),
		"a directory path": t.TempDir(),
	} {
		sess := "sess-" + strings.ReplaceAll(name, " ", "-")
		out, err := execCerneStdin(t, stopWithTranscript(t, sess, projDir, tr), "hook", "stop-check")
		if err != nil || strings.TrimSpace(out) != "" {
			t.Errorf("%s: output %q, err %v; want silence", name, out, err)
		}
	}
	if out, err := execCerneStdin(t, "{broken", "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("invalid input: %q, %v", out, err)
	}
	// stop_hook_active is our own continuation: never a reminder.
	tr := stopTranscript(t, three, nil)
	payload := strings.Replace(stopWithTranscript(t, "sess-active", projDir, tr), `"session_id"`, `"stop_hook_active":true,"session_id"`, 1)
	if out, err := execCerneStdin(t, payload, "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("stop_hook_active: %q, %v", out, err)
	}
}

// F-0548 crit. 12: stopResearch itself refuses an empty or unsafe session id,
// so no marker lands at the root of <cache>/stop-research.
func TestStopResearchEmptySessionID(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	tr := stopTranscript(t, []string{webCall("a", "WebSearch"), webCall("b", "WebSearch"), webCall("c", "WebFetch")}, nil)
	for _, sess := range []string{"", "a/b", "..", "x.y"} {
		if msg, mark := stopResearch(cacheDir, repoDir, projDir, hookInput{SessionID: sess, TranscriptPath: tr}); msg != "" || mark != nil {
			t.Errorf("session %q: reminder %q", sess, msg)
		}
	}
	if _, err := os.Stat(filepath.Join(cacheDir, stopResearchSubdir)); err == nil {
		t.Error("a marker dir was created")
	}
	if msg, _ := stopResearch(cacheDir, repoDir, projDir, hookInput{SessionID: "ok", TranscriptPath: tr}); msg == "" {
		t.Error("control: a safe session id must get the reminder")
	}
}

func stopTranscriptRaw(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "raw.jsonl")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// F-0809 crit. 7: in a knowledge project the reminder has the agent offer the
// record, never write it by itself.
func TestHookStopCheckResearchReminderKnowledge(t *testing.T) {
	projDir, _, _ := setupProject(t)
	markKnowledge(t, projDir)
	tr := stopTranscript(t, []string{webCall("a", "WebSearch"), webCall("b", "WebFetch"), webCall("c", "WebSearch")}, nil)
	out, err := execCerneStdin(t, stopWithTranscript(t, "sess-kb", projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	for _, want := range []string{"3 web searches/fetches", "Offer the person to record it", "only after their yes", "cerne research new", "Lacunas"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Record it so the next session") {
		t.Errorf("the reminder still tells the agent to record:\n%s", out)
	}
}
