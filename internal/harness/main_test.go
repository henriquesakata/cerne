package harness

import (
	"os"
	"testing"
	"time"
)

// TestMain keeps the user's real host settings ([llm], F-0414) and any
// subscription CLI on PATH out of this package's tests: meta_items loads the
// project config.
func TestMain(m *testing.M) {
	os.Setenv("CERNE_NO_CLI_DETECT", "1")
	dir, err := os.MkdirTemp("", "cerne-config-")
	if err != nil {
		panic(err)
	}
	os.Setenv("CERNE_CONFIG_DIR", dir)
	// B-0119: the git budgets (2 s each) are wall-clock; a loaded machine spends
	// them and makes git-reading tests fail. Pin them wide for the whole package;
	// a test of the budget itself sets its own.
	instrGitBudget, instrFallbackBudget = time.Hour, time.Hour
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
