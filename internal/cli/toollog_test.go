package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var tlBase = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

// tlLine is a transcript line at tlBase + sec seconds; extra is merged into it.
func tlLine(sec int, typ string, content any, extra map[string]any) string {
	m := map[string]any{
		"type": typ, "timestamp": tlBase.Add(time.Duration(sec) * time.Second).Format("2006-01-02T15:04:05.000Z"),
		"message": map[string]any{"role": typ, "content": content},
	}
	for k, v := range extra {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func tlUse(sec int, id, name string) string {
	return tlLine(sec, "assistant", []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{"query": "secret"}}}, nil)
}

// tlTranscript writes <dir>/sess-tl.jsonl with the lines and, when sub is not
// nil, a subagent of the given type.
func tlTranscript(t *testing.T, lines, sub []string, agentType string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "sess-tl.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if sub != nil {
		d := filepath.Join(dir, "sess-tl", "subagents")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "agent-1.jsonl"), []byte(strings.Join(sub, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if agentType != "" {
			_ = os.WriteFile(filepath.Join(d, "agent-1.meta.json"), []byte(`{"agentType":"`+agentType+`"}`), 0o644)
		}
	}
	return path
}

// toolLogCalls sums the calls per "agent/tool" in the project's toollog.
func toolLogCalls(t *testing.T, repoDir string) map[string]int {
	t.Helper()
	out := map[string]int{}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(repoDir), "toollog.ndjson"))
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(raw), "\n") {
		var r struct {
			Agent, Tool string
			Calls       int
		}
		if json.Unmarshal([]byte(l), &r) == nil && r.Tool != "" {
			out[r.Agent+"/"+r.Tool] += r.Calls
		}
	}
	return out
}

func stopTL(t *testing.T, sess, projDir, tr string) string {
	t.Helper()
	out, err := execCerneStdin(t, stopWithTranscript(t, sess, projDir, tr), "hook", "stop-check")
	if err != nil {
		t.Fatalf("hook stop-check: %v\n%s", err, out)
	}
	return out
}

// F-0684 crit. 1
func TestHookStopRecordsToolCalls(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	offWorkReminder(t, projDir)
	lines := []string{tlLine(0, "user", "go", nil), tlUse(1, "m1", "Bash"), tlUse(2, "m2", "Agent")}
	tr := tlTranscript(t, lines, []string{tlUse(3, "s1", "Grep"), tlUse(4, "s2", "Grep")}, "Explore")
	stopTL(t, "sess-tl", projDir, tr)
	want := map[string]int{"main/Bash": 1, "main/Agent": 1, "Explore/Grep": 2}
	if got := toolLogCalls(t, repoDir); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("log = %v; want %v", got, want)
	}
	stopTL(t, "sess-tl", projDir, tr) // the same turn again: nothing new
	if got := toolLogCalls(t, repoDir); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("a second Stop on the same turn recorded again: %v", got)
	}
	// The harness continues the turn by itself (no typed prompt): only the new calls count.
	lines = append(lines, tlLine(10, "user", "bg done", map[string]any{"origin": map[string]any{"kind": "task-notification"}}), tlUse(11, "m3", "Read"))
	tr2 := tlTranscript(t, lines, []string{tlUse(3, "s1", "Grep"), tlUse(4, "s2", "Grep")}, "Explore")
	stopTL(t, "sess-tl", projDir, tr2)
	want["main/Read"] = 1
	if got := toolLogCalls(t, repoDir); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("log after the continuation = %v; want %v", got, want)
	}
}

// F-0684 crit. 1
func TestHookStopToolLogSkipsSubagentAndCopilot(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	offWorkReminder(t, projDir)
	tr := tlTranscript(t, []string{tlLine(0, "user", "go", nil), tlUse(1, "m1", "Bash")}, nil, "")
	b, _ := json.Marshal(map[string]any{"session_id": "sess-sub", "cwd": projDir, "transcript_path": tr, "hook_event_name": "Stop", "agent_id": "a1"})
	if _, err := execCerneStdin(t, string(b), "hook", "stop-check"); err != nil {
		t.Fatal(err)
	}
	if _, err := execCerneStdin(t, stopWithTranscript(t, "sess-cop", projDir, tr), "hook", "stop-check", "--format", "copilot"); err != nil {
		t.Fatal(err)
	}
	if got := toolLogCalls(t, repoDir); len(got) != 0 {
		t.Fatalf("log = %v; want nothing", got)
	}
}

// F-0684 crit. 6
func TestHookStopToolLogFailOpen(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	// A turn long enough that the work reminder answers, so the output is not empty.
	var lines = []string{tlLine(0, "user", "go", nil)}
	for i := 0; i <= maxLookupCalls; i++ {
		lines = append(lines, tlUse(i+1, fmt.Sprintf("r%d", i), "Read"))
	}
	tr := tlTranscript(t, lines, nil, "")
	want := stopTL(t, "sess-ok", projDir, tr)
	if strings.TrimSpace(want) == "" || len(toolLogCalls(t, repoDir)) == 0 {
		t.Fatalf("the reference run answered %q and logged %v", want, toolLogCalls(t, repoDir))
	}
	log := filepath.Join(filepath.Dir(repoDir), "toollog.ndjson")
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(log, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := stopTL(t, "sess-dir", projDir, tr); got != want {
		t.Errorf("with the log a directory the answer changed:\n%q\nwant\n%q", got, want)
	}
	// A transcript that cannot be read, a payload that is not JSON: no failure.
	stopTL(t, "sess-gone", projDir, filepath.Join(t.TempDir(), "missing.jsonl"))
	if _, err := execCerneStdin(t, "not json", "hook", "stop-check"); err != nil {
		t.Errorf("a malformed payload failed the hook: %v", err)
	}
}

// F-0684 crit. 1: when the Stop hook's own reminder made the agent go on, the
// next Stop carries stop_hook_active; the hook stays silent there (F-0294),
// but the calls of that continuation are recorded.
func TestHookStopActiveRecordsTheContinuation(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	offWorkReminder(t, projDir)
	lines := []string{tlLine(0, "user", "go", nil), tlUse(1, "m1", "Bash")}
	stopTL(t, "sess-tl", projDir, tlTranscript(t, lines, nil, ""))
	lines = append(lines, tlUse(5, "m2", "Bash"), tlUse(6, "m3", "Read"))
	tr := tlTranscript(t, lines, nil, "")
	b, _ := json.Marshal(map[string]any{"session_id": "sess-tl", "cwd": projDir, "transcript_path": tr, "hook_event_name": "Stop", "stop_hook_active": true})
	out, err := execCerneStdin(t, string(b), "hook", "stop-check")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("an active Stop spoke: %q", out)
	}
	want := map[string]int{"main/Bash": 2, "main/Read": 1}
	if got := toolLogCalls(t, repoDir); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("log = %v; want %v", got, want)
	}
}
