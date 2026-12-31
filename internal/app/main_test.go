package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain keeps the subscription-CLI detection (F-0414) off: no test of this
// package may reach a real claude/codex/gemini on PATH. It also drops the
// agent-shell markers of Claude Code, Cursor and Copilot CLI (B-0030, F-0428,
// F-0444) inherited from the invoking environment: a suite run from such an
// agent would otherwise act as an agent wherever a test clears CERNE_ACTOR to
// play the human (N-0251); tests that need one set it per case.
func TestMain(m *testing.M) {
	os.Setenv("CERNE_NO_CLI_DETECT", "1")
	for _, marker := range []string{"CLAUDECODE", "CURSOR_AGENT", "COPILOT_CLI", "CODEX_THREAD_ID"} {
		os.Unsetenv(marker)
	}
	os.Unsetenv("CERNE_ACTOR")                  // F-0810: an inherited actor would make every approve an agent's
	os.Unsetenv("CURSOR_CONVERSATION_ID")       // F-0525: Cursor's conversation id must not leak into tests
	os.Unsetenv("CLAUDE_CODE_SESSION_ATTENDED") // B-0162: nor its unattended marker
	os.Unsetenv("ORCA_STRUCTURED_SESSION")      // F-0813: nor an Orca session's, which would read as attended
	os.Unsetenv("CLAUDE_CODE_SESSION_ID")       // F-0588: nor Claude Code's own session id
	os.Unsetenv("CERNE_SESSION")                // F-0642: adoption reads the session, so no test inherits the live one
	// And the host settings (a [llm] saved from the UI reaches every LoadConfig).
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
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
