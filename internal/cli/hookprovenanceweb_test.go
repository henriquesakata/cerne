package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

var pwBase = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

func pwAt(min int) time.Time { return pwBase.Add(time.Duration(min) * time.Minute) }

// pwTranscript writes a Claude Code transcript: one assistant line per entry,
// a web call (WebSearch) or a Bash call, at the given minute.
func pwTranscript(t *testing.T, calls map[int]string) string {
	t.Helper()
	var b strings.Builder
	for min, name := range calls {
		line, _ := json.Marshal(map[string]any{
			"type": "assistant", "timestamp": pwAt(min).Format("2006-01-02T15:04:05.000Z"),
			"message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "tool_use", "id": "t" + name + string(rune('a'+min)), "name": name, "input": map[string]any{}},
			}},
		})
		b.Write(line)
		b.WriteByte('\n')
	}
	p := filepath.Join(t.TempDir(), "sess.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func pwBind(t *testing.T, repoDir, sess, entity string, at time.Time) {
	t.Helper()
	if err := cost.AppendBind(filepath.Dir(repoDir), cost.Bind{Session: sess, Entity: entity, Harness: cost.HarnessClaudeCode, TS: at}); err != nil {
		t.Fatal(err)
	}
}

// pwRun runs the provenance hook for command in session sess over a transcript
// and reports whether the reminder came.
func pwRun(t *testing.T, projDir, sess, transcript, command string) bool {
	t.Helper()
	payload := map[string]any{
		"session_id": sess, "cwd": projDir, "tool_name": "Bash", "transcript_path": transcript,
		"tool_input": map[string]any{"command": command}, "tool_response": map[string]any{"stdout": "ok"},
	}
	raw, _ := json.Marshal(payload)
	out, err := execCerneStdin(t, string(raw), "hook", "provenance")
	if err != nil {
		t.Fatalf("hook provenance: %v\n%s", err, out)
	}
	return strings.Contains(out, "reference new")
}

// F-0655 crit. 1, 2, 4: feature complete reminds only when the session used the
// web since the card started; a transcript that cannot be read reminds.
func TestHookProvenanceCompleteWindow(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	const complete = "cerne feature complete F-0001"
	pwBind(t, repoDir, "mine", "F-0001", pwAt(10))
	pwBind(t, repoDir, "mine", "F-0002", pwAt(1)) // another card, earlier: no window
	for name, tc := range map[string]struct {
		sess       string
		calls      map[int]string
		transcript string
		want       bool
	}{
		"no web at all":                 {"mine", map[int]string{5: "Bash", 20: "Bash"}, "", false},
		"web after the card started":    {"mine", map[int]string{5: "Bash", 20: "WebSearch"}, "", true},
		"web only before the start":     {"mine", map[int]string{5: "WebFetch", 20: "Bash"}, "", false},
		"card started in other session": {"other", map[int]string{5: "WebFetch", 20: "Bash"}, "", true},
		"other session, no web":         {"other", map[int]string{5: "Bash"}, "", false},
		"missing transcript":            {"mine", nil, "/nonexistent/sess.jsonl", true},
		"no transcript path":            {"mine", nil, "-", true},
	} {
		tr := tc.transcript
		switch tr {
		case "":
			tr = pwTranscript(t, tc.calls)
		case "-":
			tr = ""
		}
		if got := pwRun(t, projDir, tc.sess, tr, complete); got != tc.want {
			t.Errorf("%s: reminder = %v, want %v", name, got, tc.want)
		}
	}
}

// F-0655 crit. 1, 2: a work started with --ref on the card opens its window.
func TestHookProvenanceCompleteWindowFromWork(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	w := store.Work{ID: "W-0001", Title: "x", State: domain.WorkActive, Refs: []string{"F-0001"}}
	if err := store.SaveWork(repoDir, w); err != nil {
		t.Fatal(err)
	}
	pwBind(t, repoDir, "mine", "W-0001", pwAt(10))
	before := pwTranscript(t, map[int]string{5: "WebSearch", 20: "Bash"})
	after := pwTranscript(t, map[int]string{15: "WebSearch"})
	if pwRun(t, projDir, "mine", before, "cerne feature complete F-0001") {
		t.Error("web only before the work started: want silence")
	}
	if !pwRun(t, projDir, "mine", after, "cerne feature complete F-0001") {
		t.Error("web after the work started: want the reminder")
	}
}

// F-0655 crit. 3: a decision counts the whole session.
func TestHookProvenanceDecisionWholeSession(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	pwBind(t, repoDir, "mine", "F-0001", pwAt(10)) // a decision ignores the window
	web := pwTranscript(t, map[int]string{5: "WebFetch"})
	none := pwTranscript(t, map[int]string{5: "Bash"})
	for _, cmd := range []string{`cerne decision new "X"`, "cerne decision supersede D-0001 --by D-0002"} {
		if !pwRun(t, projDir, "mine", web, cmd) {
			t.Errorf("%s with web: want the reminder", cmd)
		}
		if pwRun(t, projDir, "mine", none, cmd) {
			t.Errorf("%s without web: want silence", cmd)
		}
	}
}

// F-0655 crit. 1, 2, 4: the Copilot envelope reads the session's events.jsonl.
func TestHookProvenanceCopilotWeb(t *testing.T) {
	projDir, _, _ := setupProject(t)
	fx := func(n string) string {
		p, err := filepath.Abs(filepath.Join("..", "cost", "testdata", "copilot-turn", n))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	cmd := "cerne feature complete F-0001"
	for name, tc := range map[string]struct {
		path string
		want bool
	}{
		"with web":    {fx("synthetic-web-unrecorded.events.jsonl"), true},
		"without web": {fx("app-1.8.0-turn-no-work.events.jsonl"), false},
		"no events":   {filepath.Join(t.TempDir(), "events.jsonl"), true},
		"no path":     {"", true},
	} {
		extra := `,"tool_result":{"result_type":"success","text_result_for_llm":"ok\n<shellId: 0 completed with exit code 0>"}`
		if tc.path != "" {
			extra += `,"transcriptPath":` + jsonString(tc.path)
		}
		stdin := copilotPayload("sess-p", projDir, "PostToolUse", "Bash", `{"command":`+jsonString(cmd)+`}`, extra)
		out, err := execCerneStdin(t, stdin, "hook", "provenance", "--format", "copilot")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := strings.Contains(out, "reference new"); got != tc.want {
			t.Errorf("%s: reminder = %v, want %v\n%s", name, got, tc.want, out)
		}
	}
}

// F-0655 crit. 5: the push reminder for an unregistered URL does not look at
// the transcript: it comes with no web call and with no transcript at all.
func TestHookProvenancePushReminderIgnoresTranscript(t *testing.T) {
	projDir, _, _ := setupProject(t)
	writeAuthoredDoc(t, projDir, ".docs/current/features/F-0001-coisa/spec.md", "F-0001",
		"Baseado em https://exemplo.org/artigo-que-moldou.")
	for name, tr := range map[string]string{"no web": pwTranscript(t, map[int]string{5: "Bash"}), "no transcript": ""} {
		payload, _ := json.Marshal(map[string]any{
			"session_id": "s", "cwd": projDir, "tool_name": "Bash", "transcript_path": tr,
			"tool_input": map[string]any{"command": "cerne push"}, "tool_response": map[string]any{"stdout": "Sent: 1 document(s)."},
		})
		out, err := execCerneStdin(t, string(payload), "hook", "provenance")
		if err != nil || !strings.Contains(out, "F-0172") || !strings.Contains(out, "https://exemplo.org/artigo-que-moldou") {
			t.Errorf("%s: err=%v, want the push reminder:\n%s", name, err, out)
		}
	}
}
