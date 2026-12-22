package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/room"
)

// B-0147: a subagent's tool hook runs under its parent's session id, so what
// it took from the channel was taken from the parent, which never got the
// message.
func TestSubagentToolPointLeavesParentChannel(t *testing.T) {
	const cmd = "go test ./..."
	// in returns the payload as the hook fires inside a subagent: the parent's
	// session_id plus the child's agent_id (Claude Code and Codex).
	in := func(t *testing.T, payload string) string {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal([]byte(payload), &m); err != nil {
			t.Fatal(err)
		}
		m["agent_id"] = "a1b2"
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	patch := func(p string) string {
		return hookJSON(t, "sess-a", p, "apply_patch", map[string]any{
			"command": "*** Begin Patch\n*** Update File: " + filepath.Join(p, "a.go") + "\n*** End Patch",
		}, nil)
	}
	for _, c := range []struct {
		name  string
		child func(p string) string
		args  []string
	}{
		{"claude before a command", func(p string) string { return in(t, bashJSON(t, "sess-a", p, cmd)) }, []string{"hook", "tool-notes"}},
		{"claude before an edit", func(p string) string {
			return in(t, hookJSON(t, "sess-a", p, "Edit", map[string]any{"file_path": filepath.Join(p, "a.go")}, nil))
		}, []string{"hook", "work-gate"}},
		{"codex before a command", func(p string) string { return in(t, bashJSON(t, "sess-a", p, cmd)) }, []string{"hook", "tool-notes", "--format", "codex"}},
		{"codex before an edit", func(p string) string { return in(t, patch(p)) }, []string{"hook", "work-gate", "--format", "codex"}},
		{"copilot after a command", func(p string) string {
			raw, err := json.Marshal(map[string]any{
				"sessionId": "child-1", "parentAgentId": "sess-a", "cwd": p,
				"toolName": "bash", "toolArgs": map[string]any{"command": cmd},
			})
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}, []string{"hook", "tool-notes", "--after", "--format", "copilot"}},
	} {
		for _, next := range []struct {
			name  string
			stdin func(p string) string
			args  []string
		}{
			{"next tool call", func(p string) string { return bashJSON(t, "sess-a", p, cmd) }, []string{"hook", "tool-notes"}},
			{"next prompt", func(p string) string { return promptJSON(t, "sess-a", p, "continua") }, []string{"hook", "prompt-notes"}},
		} {
			t.Run(c.name+", "+next.name, func(t *testing.T) {
				t.Setenv("COPILOT_CLI", "")
				projDir, repoDir, _ := channelContactFixture(t)

				out, err := execCerneStdin(t, c.child(projDir), c.args...)
				if err != nil || strings.Contains(out, "build verde") {
					t.Errorf("subagent %v: %v\n%s", c.args, err, out)
				}
				if dels := channelDeliveries(t, repoDir); len(dels) != 0 {
					t.Errorf("subagent tool point recorded a delivery: %+v", dels)
				}
				out, err = execCerneStdin(t, next.stdin(projDir), next.args...)
				if err != nil || !strings.Contains(out, "build verde") {
					t.Fatalf("parent lost the message to its subagent: %v\n%q", err, out)
				}
			})
		}
	}
}

func channelDeliveries(t *testing.T, repoDir string) []room.Delivery {
	t.Helper()
	dels, err := room.OpenChannel(filepath.Join(filepath.Dir(repoDir), "rooms")).Deliveries()
	if err != nil {
		t.Fatal(err)
	}
	return dels
}
