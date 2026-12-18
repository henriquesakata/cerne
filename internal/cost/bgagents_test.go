package cost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	bgLaunchBool = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_A","name":"Agent","input":{"prompt":"x","run_in_background":true}}]}}`
	bgLaunchStr  = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_A","name":"Agent","input":{"prompt":"x","run_in_background":"true"}}]}}`
	bgForeground = `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_A","name":"Agent","input":{"prompt":"x"}}]}}`
	bgSidechain  = `{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"tool_use","id":"toolu_S","name":"Agent","input":{"run_in_background":true}}]}}`
	bgNotifyA    = `{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"<task-notification>\n<task-id>t1</task-id>\n<tool-use-id>toolu_A</tool-use-id>\n<status>completed</status>\n</task-notification>"}}`
	bgNotifyB    = `{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"<task-notification><tool-use-id>toolu_B</tool-use-id><status>completed</status></task-notification>"}}`
)

func bgTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// F-0651 crit. 3, 4, 5
func TestBackgroundAgentsPending(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"launched, no notification (bool)", []string{bgLaunchBool}, true},
		{"launched, no notification (string)", []string{bgLaunchStr}, true},
		{"launched then finished", []string{bgLaunchBool, bgNotifyA}, false},
		{"another agent's notification does not end it", []string{bgLaunchBool, bgNotifyB}, true},
		{"foreground agent", []string{bgForeground}, false},
		{"sidechain launch is not the session's", []string{bgSidechain}, false},
		{"no agents", []string{`{"type":"user","message":{"content":"hi"}}`}, false},
	}
	for _, c := range cases {
		got, err := BackgroundAgentsPending(bgTranscript(t, c.lines...))
		if err != nil || got != c.want {
			t.Errorf("%s: pending=%v err=%v, want %v", c.name, got, err, c.want)
		}
	}
	if _, err := BackgroundAgentsPending(filepath.Join(t.TempDir(), "missing.jsonl")); err == nil {
		t.Error("unreadable transcript: want an error")
	}
}
