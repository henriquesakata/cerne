package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// TestMain neutralizes CERNE_ACTOR inherited from the invoking environment
// (agent sessions carry CERNE_ACTOR=agent, stamped by `cerne hook install`,
// which would trip the F-0131 human gate on approve/accept): tests act as a
// human by default; gate tests opt back in per-case via t.Setenv.
//
// It also points the user-level config dir (the global model catalog, F-0311)
// at a throwaway dir: no test reads or writes the real profile. Likewise the
// Claude Code config dir (the transcripts cost reads, F-0309) and its
// CLAUDECODE marker: no test reads real transcripts or inherits the agent's
// harness; cost tests opt in per-case via t.Setenv.
func TestMain(m *testing.M) {
	// F-0478: a copy of this test binary stands in for the cerne on disk in
	// the restart test (uiHelperMain).
	if os.Getenv("CERNE_TEST_UI_HELPER") == "1" {
		os.Exit(uiHelperMain())
	}
	// F-0414: never probe PATH for a subscription CLI (children inherit this).
	os.Setenv("CERNE_NO_CLI_DETECT", "1")
	os.Unsetenv("CERNE_ACTOR")
	os.Unsetenv("CURSOR_AGENT")    // Cursor's agent-shell marker counts as an agent too (F-0428)
	os.Unsetenv("COPILOT_CLI")     // and Copilot CLI's (F-0444); CLAUDECODE is dropped below (B-0030)
	os.Unsetenv("CODEX_THREAD_ID") // and Codex's (B-0051)
	// B-0084: room join/open store a credential keyed by CERNE_SESSION, and
	// room commands read it and the CERNE_ROOM_* variables; room tests opt in.
	os.Unsetenv("CERNE_SESSION")
	os.Unsetenv("CURSOR_CONVERSATION_ID")       // F-0525: Cursor's conversation id must not leak into tests
	os.Unsetenv("CLAUDE_CODE_SESSION_ATTENDED") // B-0162: nor its unattended marker
	os.Unsetenv("ORCA_STRUCTURED_SESSION")       // F-0813: nor an Orca session's, which would read as attended
	os.Unsetenv("CLAUDE_CODE_SESSION_ID")       // F-0588: nor Claude Code's own session id
	os.Unsetenv("CERNE_ROOM_SESSION")
	os.Unsetenv("CERNE_ROOM_FACILITATOR")
	dir, err := os.MkdirTemp("", "cerne-config-")
	if err != nil {
		panic(err)
	}
	os.Setenv("CERNE_CONFIG_DIR", dir)
	// F-0628: no test reads the machine's Copilot sessions: its home is empty
	// and no shell id names a session in it.
	os.Setenv("COPILOT_HOME", filepath.Join(dir, "copilot"))
	os.Setenv("CODEX_HOME", filepath.Join(dir, "codex")) // F-0669: nor Codex's rollouts
	os.Unsetenv("COPILOT_AGENT_SESSION_ID")
	os.Unsetenv("CLAUDECODE")
	os.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude"))
	os.Setenv("CURSOR_CONFIG_DIR", filepath.Join(dir, "cursor")) // F-0513: nor Cursor's
	claudeRoots = func() []string { return strings.Split(os.Getenv("CLAUDE_CONFIG_DIR"), ",") }
	app.CostRoots = claudeRoots
	// F-0806: no test spawns the queue's process (B-0180); it applies in
	// process. A runner's CI would write on the spot and hide the queue.
	os.Unsetenv("CI")
	startQueue = func(_, repoDir string) error {
		_ = app.ApplyQueue(repoDir, time.Now())
		return nil
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
