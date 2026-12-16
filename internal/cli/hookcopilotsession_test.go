package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// Synthetic ids of a Copilot session: its folder and a subagent's agentId.
const (
	cpFolder = "11111111-1111-4111-8111-111111111111"
	cpAgent  = "22222222-2222-4222-8222-222222222222"
)

// copilotHomeWithSubagent sets COPILOT_HOME to a home whose session cpFolder
// has a line of the subagent cpAgent, and COPILOT_CLI=1 (no CLAUDECODE).
func copilotHomeWithSubagent(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "session-state", cpFolder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"subagent.started","agentId":"` + cpAgent + `","data":{"model":"model-sub"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COPILOT_HOME", home)
	t.Setenv("COPILOT_CLI", "1")
	t.Setenv("CLAUDECODE", "")
}

// F-0628 crit. 5
func TestDecodeHookInput_CopilotSubagentToolCall(t *testing.T) {
	copilotHomeWithSubagent(t)
	tool := func(sess string) []byte {
		return []byte(`{"sessionId":"` + sess + `","toolName":"bash","toolArgs":{"command":"cerne work start x"}}`)
	}
	for _, tc := range []struct {
		name             string
		env              map[string]string
		payload          []byte
		wantSess, wantAg string
	}{
		{"a subagent's call is session folder plus agent", nil, tool(cpAgent), cpFolder, cpAgent},
		{"the main thread's call is untouched", nil, tool(cpFolder), cpFolder, ""},
		{"an id nobody knows is untouched", nil, tool("44444444-4444-4444-8444-444444444444"), "44444444-4444-4444-8444-444444444444", ""},
		{"no COPILOT_CLI", map[string]string{"COPILOT_CLI": ""}, tool(cpAgent), cpAgent, ""},
		{"a Claude Code opened from a Copilot shell", map[string]string{"CLAUDECODE": "1"}, tool(cpAgent), cpAgent, ""},
		{"an agent the payload already names", nil, []byte(`{"sessionId":"` + cpAgent + `","agentId":"other","toolName":"bash"}`), cpAgent, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			in := decodeBytes(t, tc.payload)
			if in.SessionID != tc.wantSess || in.AgentID != tc.wantAg {
				t.Fatalf("session %q agent %q, want %q %q", in.SessionID, in.AgentID, tc.wantSess, tc.wantAg)
			}
		})
	}
}

// F-0628 crit. 5: the subagent's own `work start` binds <session>.<agent>,
// never <agent> alone, so boundElsewhere does not take it for another session.
func TestHookBindWorkCopilotSubagentKey(t *testing.T) {
	copilotHomeWithSubagent(t)
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	seedResultFeatures(t, repoDir, domain.StateInDevelopment)
	startedNow(t, repoDir, "F-0001")
	payload := copilotToolIn(t, cpAgent, projDir, "bash", map[string]any{"command": "cerne feature start F-0001"})
	if out, err := execCerneStdin(t, payload, "hook", "bind-work", "--format", "copilot"); err != nil {
		t.Fatalf("hook bind-work: %v\n%s", err, out)
	}
	if id, ok, err := app.CurrentBinding(cacheDir, repoDir, cpFolder, cpAgent); err != nil || !ok || id != "F-0001" {
		t.Fatalf("binding of (folder, agent) = (%q, %v, %v), want F-0001", id, ok, err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "sessions", cpAgent)); !os.IsNotExist(err) {
		t.Fatalf("sessions/%s exists (%v): the subagent bound as a session of its own", cpAgent, err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "sessions", cpFolder+"."+cpAgent)); err != nil {
		t.Fatalf("sessions/<folder>.<agent>: %v", err)
	}
}
