package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// cpCall is one tool call of a Copilot turn: its name, arguments and outcome.
type cpCall struct {
	name string
	args map[string]any
	fail bool
}

// copilotEvents writes an events.jsonl, as Copilot spells it, with one prompt
// and the calls, and returns its path (never the real ~/.copilot).
func copilotEvents(t *testing.T, calls ...cpCall) string {
	t.Helper()
	line := func(typ string, data map[string]any, extra map[string]any) string {
		m := map[string]any{"type": typ, "timestamp": "2026-12-18T10:00:00.000Z", "data": data}
		for k, v := range extra {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	lines := []string{
		line("session.start", map[string]any{"copilotVersion": "1.0.128", "producer": "copilot-agent"}, nil),
		line("user.message", map[string]any{"content": "do the thing"}, nil),
	}
	for i, c := range calls {
		id := fmt.Sprintf("toolu_%d", i)
		lines = append(lines,
			line("assistant.message", map[string]any{"content": "", "toolRequests": []any{map[string]any{"toolCallId": id, "name": c.name, "arguments": c.args}}}, nil),
			line("tool.execution_complete", map[string]any{"toolCallId": id, "success": !c.fail}, nil))
	}
	p := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func cpView(n int) []cpCall {
	var cs []cpCall
	for range n {
		cs = append(cs, cpCall{name: "view", args: map[string]any{"path": "/x"}})
	}
	return cs
}

func cpWeb() []cpCall {
	return []cpCall{{name: "web_search"}, {name: "web_fetch"}, {name: "web_search"}}
}

// stopReason runs the Copilot stop-check and returns the reason it blocked
// with, "" when it said nothing.
func stopReason(t *testing.T, projDir, sess, events string, extra map[string]any) string {
	t.Helper()
	m := map[string]any{"transcriptPath": events}
	for k, v := range extra {
		m[k] = v
	}
	out, err := execCerneStdin(t, copilotStopIn(t, sess, projDir, m), "hook", "stop-check", "--format", "copilot")
	if err != nil {
		t.Fatalf("stop-check: %v\n%s", err, out)
	}
	if strings.TrimSpace(out) == "" {
		return ""
	}
	if strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatalf("want one envelope, got %q", out)
	}
	var env map[string]string
	if err := json.Unmarshal([]byte(out), &env); err != nil || env["decision"] != "block" {
		t.Fatalf("not a decision:block envelope: %q (%v)", out, err)
	}
	return env["reason"]
}

// F-0707 crit. 10: unchanged for Copilot (this test and the two below).
// F-0648 crit. 1, 6: an unbound Copilot session whose turn made more than a
// lookup is told to open a work, once, in the decision:block envelope; the
// stop_hook_active stop, a subagent's, the setting off and a reminded session
// stay silent.
func TestStopWorkReminderCopilot(t *testing.T) {
	projDir, _, _ := setupProject(t)
	const want = "has no work open"
	ev := copilotEvents(t, cpView(maxLookupCalls+1)...)

	if r := stopReason(t, projDir, "sess-a", ev, map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	if r := stopReason(t, projDir, "sess-a", ev, map[string]any{"agentId": "sub", "agentType": "explore", "parentAgentId": "sess-a"}); r != "" {
		t.Errorf("subagent stop: %q", r)
	}
	if r := stopReason(t, projDir, "sess-lookup", copilotEvents(t, cpView(maxLookupCalls)...), nil); strings.Contains(r, want) {
		t.Errorf("a lookup was reminded: %q", r)
	}
	if r := stopReason(t, projDir, "sess-edit", copilotEvents(t, cpCall{name: "create", args: map[string]any{"path": "/x"}}), nil); !strings.Contains(r, want) {
		t.Errorf("an edit turn was not reminded: %q", r)
	}
	r := stopReason(t, projDir, "sess-a", ev, nil)
	// F-0648 crit. 1
	if !strings.Contains(r, want) || !strings.Contains(r, "cerne work start") {
		t.Fatalf("reminder lacks the work text: %q", r)
	}
	if r := stopReason(t, projDir, "sess-a", ev, nil); r != "" {
		t.Errorf("second stop of the session: %q", r)
	}
	offWorkReminder(t, projDir)
	if r := stopReason(t, projDir, "sess-off", ev, nil); r != "" {
		t.Errorf("work_reminder off: %q", r)
	}
}

// F-0648 crit. 2, 6: three web calls and no research recorded get the
// reminder once; a recorded research, a failed one aside, silences it.
func TestStopResearchCopilot(t *testing.T) {
	projDir, _, _ := setupProject(t)
	const want = "recorded no research"
	record := cpCall{name: "bash", args: map[string]any{"command": "cerne research new \"Q\" --file r.md"}}

	if r := stopReason(t, projDir, "sess-r", copilotEvents(t, cpWeb()...), map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	if r := stopReason(t, projDir, "sess-done", copilotEvents(t, append(cpWeb(), record)...), nil); strings.Contains(r, want) {
		t.Errorf("a recorded research was reminded: %q", r)
	}
	record.fail = true
	ev := copilotEvents(t, append(cpWeb(), record)...)
	r := stopReason(t, projDir, "sess-r", ev, nil)
	if !strings.Contains(r, want) || !strings.Contains(r, "3 web searches/fetches") {
		t.Fatalf("a failed record must not count: %q", r)
	}
	if r := stopReason(t, projDir, "sess-r", ev, nil); strings.Contains(r, want) {
		t.Errorf("second stop of the session: %q", r)
	}
	cfg, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(cfg, []byte("\n[hooks]\nresearch_reminder = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := stopReason(t, projDir, "sess-off", ev, nil); strings.Contains(r, want) {
		t.Errorf("research_reminder off: %q", r)
	}
}

// F-0648 crit. 3, 6: a session bound to an empty-log W- after minFindingCalls
// calls is told to log its findings, once per (session, W-), in the one
// envelope it shares with the closeout.
func TestStopFindingsCopilot(t *testing.T) {
	projDir, repoDir := findingsProject(t, "sess-f")
	ev := copilotEvents(t, cpView(minFindingCalls)...)

	if r := stopReason(t, projDir, "sess-f", ev, map[string]any{"stop_hook_active": true}); r != "" {
		t.Errorf("stop_hook_active: %q", r)
	}
	r := stopReason(t, projDir, "sess-f", ev, nil)
	for _, want := range []string{"is still active as this turn ends", `cerne work log W-0001 "<finding>"`} {
		if strings.Count(r, want) != 1 {
			t.Errorf("reason lacks one %q:\n%s", want, r)
		}
	}
	if r := stopReason(t, projDir, "sess-f", ev, nil); strings.Contains(r, "work log") {
		t.Errorf("second stop: %q", r)
	}
	if err := app.BindSession(filepath.Dir(repoDir), "sess-few", "W-0001"); err != nil {
		t.Fatal(err)
	}
	if r := stopReason(t, projDir, "sess-few", copilotEvents(t, cpView(minFindingCalls-1)...), nil); strings.Contains(r, "work log") {
		t.Errorf("below the threshold: %q", r)
	}
}

// F-0648 crit. 5: an events.jsonl that is missing, truncated or of another
// format ends in silence and exit 0 (N-0021).
func TestStopCheckCopilotFailOpen(t *testing.T) {
	projDir, _, _ := setupProject(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name, "events.jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	b, _ := os.ReadFile(copilotEvents(t, append(cpView(6), cpWeb()...)...))
	for name, p := range map[string]string{
		"missing":   filepath.Join(dir, "none", "events.jsonl"),
		"truncated": write("trunc", string(b[:strings.Index(string(b), `"user.message"`)+8])),
		"foreign":   write("foreign", `{"type":"user","message":{"content":"hi"}}`+"\n"),
		"garbage":   write("garbage", "not json\n\x00\x01\n"),
	} {
		if r := stopReason(t, projDir, "sess-"+name, p, nil); r != "" {
			t.Errorf("%s: %q; want silence", name, r)
		}
	}
}

// F-0648 crit. 5: a Claude transcript that happens to be named events.jsonl is
// not Copilot's format: silence.
// F-0648 crit. 9: a Copilot payload never reaches the Claude Code reader.
func TestStopCheckCopilotForeignEventsFile(t *testing.T) {
	projDir, _, _ := setupProject(t)
	tr := stopTranscript(t, []string{webCall("a", "WebSearch"), webCall("b", "WebFetch"), webCall("c", "WebSearch")}, nil)
	body, err := os.ReadFile(tr)
	if err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(filepath.Dir(tr), "events.jsonl")
	if err := os.WriteFile(events, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := stopReason(t, projDir, "sess-foreign", events, nil); r != "" {
		t.Errorf("foreign events.jsonl: %q; want silence", r)
	}
}
