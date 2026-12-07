package verbs_test

import (
	"os"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cli"
)

// TestMain doubles the test binary as the cerne the executor spawns: with
// CERNE_TEST_RUN_CLI=1 it IS `cerne` (no go build inside a test, works on
// every OS); CERNE_TEST_HANG=1 makes it a child that never finishes. Otherwise
// it runs the suite with CERNE_ACTOR neutralized and a throwaway config dir,
// like e2e/main_test.go.
func TestMain(m *testing.M) {
	// F-0414: never probe PATH for a subscription CLI (children inherit this).
	os.Setenv("CERNE_NO_CLI_DETECT", "1")
	if os.Getenv("CERNE_TEST_HANG") == "1" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if os.Getenv("CERNE_TEST_RUN_CLI") == "1" {
		if err := cli.Root().Execute(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Unsetenv("CERNE_ACTOR")
	// The agent-shell markers count as an agent too (B-0030, F-0428, F-0444).
	for _, marker := range []string{"CLAUDECODE", "CURSOR_AGENT", "COPILOT_CLI", "CODEX_THREAD_ID"} {
		os.Unsetenv(marker)
	}
	os.Unsetenv("CLAUDE_CODE_SESSION_ID") // F-0588: nor Claude Code's own session id
	dir, err := os.MkdirTemp("", "cerne-config-")
	if err != nil {
		panic(err)
	}
	os.Setenv("CERNE_CONFIG_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
