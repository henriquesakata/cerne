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
			return copilotJSON(t, map[string]any{
				"sessionId": "child-1", "parentAgentId": "sess-a", "cwd": p,
				"toolName": "bash", "toolArgs": map[string]any{"command": cmd},
			})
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
				// The Copilot runs its own hooks with COPILOT_CLI set and sends
				// its own payload, for the subagent and for the parent.
				copilot := strings.HasPrefix(c.name, "copilot")
				t.Setenv("COPILOT_CLI", "")
				t.Setenv("CLAUDECODE", "")
				if copilot {
					t.Setenv("COPILOT_CLI", "1")
				}
				projDir, repoDir, _ := channelContactFixture(t)

				out, err := execCerneStdin(t, c.child(projDir), c.args...)
				if err != nil || strings.Contains(out, "build verde") {
					t.Errorf("subagent %v: %v\n%s", c.args, err, out)
				}
				if dels := channelDeliveries(t, repoDir); len(dels) != 0 {
					t.Errorf("subagent tool point recorded a delivery: %+v", dels)
				}
				stdin, args := next.stdin(projDir), next.args
				if copilot {
					own := map[string]any{"sessionId": "sess-a", "cwd": projDir}
					if args[1] == "tool-notes" {
						own["toolName"], own["toolArgs"] = "bash", map[string]any{"command": cmd}
						args = []string{"hook", "tool-notes", "--after", "--format", "copilot"}
					} else {
						own["prompt"] = "continua"
						args = []string{"hook", "prompt-notes", "--format", "copilot"}
					}
					stdin = copilotJSON(t, own)
				}
				out, err = execCerneStdin(t, stdin, args...)
				if err != nil || !strings.Contains(out, "build verde") {
					t.Fatalf("parent lost the message to its subagent: %v\n%q", err, out)
				}
			})
		}
	}
}

// copilotJSON is a payload as the Copilot sends it to its own hooks.
func copilotJSON(t *testing.T, fields map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// B-0147: the copy a Copilot subagent gets at its start is its only one, and
// the Copilot's own hook was taken for the .claude layer's duplicate of itself.
func TestCopilotSubagentGetsChannelCopy(t *testing.T) {
	boardOff(t)
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
	projDir, _, _ := channelContactFixture(t)

	start := copilotJSON(t, map[string]any{"sessionId": "sess-a", "cwd": projDir, "agentId": "sub-1", "parentAgentId": "sess-a"})
	out, err := execCerneStdin(t, start, "hook", "subagent-context", "--format", "copilot")
	if err != nil || strings.Count(out, "build verde") != 1 {
		t.Fatalf("subagent start: want the copy once: %v\n%q", err, out)
	}
	if out, err := execCerneStdin(t, sessionStartJSON(t, "sess-a", projDir), "hook", "channel", "--point", "subagent"); err != nil || out != "" {
		t.Fatalf(".claude layer of a live Copilot layer spoke: %v\n%q", err, out)
	}
	call := copilotJSON(t, map[string]any{"sessionId": "sess-a", "cwd": projDir, "toolName": "bash", "toolArgs": map[string]any{"command": "go test ./..."}})
	for i, want := range []int{1, 0} {
		out, err := execCerneStdin(t, call, "hook", "tool-notes", "--after", "--format", "copilot")
		if err != nil || strings.Count(out, "build verde") != want {
			t.Fatalf("parent call %d: want the message %d time(s): %v\n%q", i+1, want, err, out)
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
