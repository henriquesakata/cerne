package cli

import (
	"context"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

// mcpChannel marks the context jsonExec runs a command in: the query log names
// the MCP channel by it (F-0590).
type mcpChannel struct{}

func mcpContext() context.Context { return context.WithValue(context.Background(), mcpChannel{}, true) }

// recordQuery appends a search or ask that answered to the project's query
// log; a failure is swallowed inside app.RecordQuery.
func recordQuery(cmd *cobra.Command, repoDir, command, text string, n int, top []string) {
	channel := "cli"
	if ctx := cmd.Context(); ctx != nil && ctx.Value(mcpChannel{}) != nil {
		channel = "mcp"
	}
	// The actor resolution the gates use: CERNE_ACTOR, or an agent shell's own
	// marker (CLAUDECODE, CURSOR_AGENT, COPILOT_CLI, CODEX_THREAD_ID).
	actor := "human"
	if app.AgentEnv() {
		actor = "agent"
	}
	app.RecordQuery(filepath.Dir(repoDir), time.Now(), command, channel, actor, text, n, top)
}
