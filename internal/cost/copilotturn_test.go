package cost

import (
	"os"
	"path/filepath"
	"testing"
)

// F-0648 crit. 2, 4, 5: the turn the Copilot events.jsonl ends in, read by
// named fields; the fixtures are real (masked) sessions of the CLI 1.0.128, the
// app 1.8.0 and the harness 1.0.125-1, plus the synthetic-* ones, hand-built
// for web tools and a failed `cerne research new`.
func TestScanCopilotTurn(t *testing.T) {
	cases := []struct {
		file              string
		web, calls, edits int
		registered        bool
	}{
		// The app turn with tools and nothing opened, up to the agentStop that answered {}.
		{"app-1.8.0-turn-no-work.events.jsonl", 0, 11, 0, false},
		// The aborted P1 and its resend open one turn; the second prompt is the turn that counts.
		{"cli-1.0.128-aborted-then-work.events.jsonl", 0, 20, 7, false},
		// The reinjected reason is not a new turn, nor is a subagent's prompt: its calls count.
		{"cli-block-reinjected.events.jsonl", 0, 16, 1, false},
		// A source:memory message in the middle of a turn, after 6 calls, is not a prompt: all 8 calls stay.
		{"synthetic-memory-mid-turn.events.jsonl", 0, 8, 0, false},
		{"synthetic-web-unrecorded.events.jsonl", 3, 3, 0, false},
		{"synthetic-web-recorded.events.jsonl", 3, 4, 0, true},
		{"synthetic-web-recorded-mcp.events.jsonl", 3, 4, 0, true},
		{"synthetic-web-record-failed.events.jsonl", 3, 4, 0, false},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			p := filepath.Join("testdata", "copilot-turn", c.file)
			ts, err := scanTurn(p)
			web, calls, edits, reg := ts.web, ts.calls, ts.edits, ts.registered
			if err != nil {
				t.Fatal(err)
			}
			if web != c.web || calls != c.calls || edits != c.edits || reg != c.registered {
				t.Errorf("scanTurn = web %d calls %d edits %d registered %v; want %d %d %d %v", web, calls, edits, reg, c.web, c.calls, c.edits, c.registered)
			}
		})
	}
}

// F-0648 crit. 5
func TestScanCopilotTurnUnreadable(t *testing.T) {
	dir := t.TempDir()
	if _, err := scanTurn(filepath.Join(dir, "events.jsonl")); err == nil {
		t.Error("missing file: want an error")
	}
	for name, body := range map[string]string{
		"empty":     "",
		"truncated": `{"type":"user.mess`,
		"foreign":   `{"type":"user","message":{"content":"hi"}}` + "\n" + `{"foo":1}` + "\n",
	} {
		p := filepath.Join(dir, name, "events.jsonl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := scanTurn(p); err == nil {
			t.Errorf("%s: want an error, the caller stays silent", name)
		}
	}
}
