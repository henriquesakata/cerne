package cli

import (
	"context"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/index"
)

// mcpChannel marks the context jsonExec runs a command in: the query log names
// the MCP channel by it (F-0590). Its value says whether the server is
// read-only: the chat turn's server writes nothing, the cache included
// (F-0530 crit. 8), so its queries go unrecorded.
type mcpChannel struct{}

func mcpContext(readOnly bool) context.Context {
	return context.WithValue(context.Background(), mcpChannel{}, readOnly)
}

// recordQuery appends a search or ask that answered to the project's query
// log, with the session of who searched (F-0602); a failure is swallowed
// inside app.RecordSessionQuery.
func recordQuery(cmd *cobra.Command, repoDir, command, text string, n int, top []string) {
	channel, actor, ok := caller(cmd)
	if !ok {
		return
	}
	app.RecordSessionQuery(filepath.Dir(repoDir), time.Now(), app.ClaudeSession(), command, channel, actor, text, n, top)
}

// recordSearch is recordQuery for a search, with the ids of the group in force
// and whether the whole answer was asked for (F-0720).
func recordSearch(cmd *cobra.Command, repoDir, text string, n int, top []string, current []index.EntityResult, details bool, shown ...string) {
	channel, actor, ok := caller(cmd)
	if !ok {
		return
	}
	var ids []string
	for _, r := range current {
		ids = append(ids, r.EntityID)
	}
	app.RecordSearch(filepath.Dir(repoDir), time.Now(), app.ClaudeSession(), channel, actor, text, n, top, ids, details, shown...)
}

// recordRead appends an entity show or context opened to the project's read
// log (F-0602), by the same caller as the query log, so a read-only MCP server
// records nothing; a failure is swallowed inside app.RecordRead. A past
// revision (--rev) and cerne's own show (--no-read-log, the MCP golden-path
// check) are not the agent opening what a search returned: no line.
func recordRead(cmd *cobra.Command, repoDir, id string) {
	if f := cmd.Flags(); f.Changed("rev") || f.Changed(noReadLogFlag) {
		return
	}
	channel, actor, ok := caller(cmd)
	if !ok {
		return
	}
	app.RecordRead(filepath.Dir(repoDir), time.Now(), id, channel, actor, app.ClaudeSession())
}

// recordNoteUse logs that this session read note id with show or note show
// (F-0692): the id, the session and the instant, never the output. A read
// outside an agent session, one by a person in a shell that carries a session
// (F-0721), a past revision and cerne's own read leave no line.
func recordNoteUse(cmd *cobra.Command, repoDir, id string) {
	sess := app.ClaudeSession()
	if f := cmd.Flags(); sess == "" || f.Changed("rev") || f.Changed(noReadLogFlag) {
		return
	}
	if _, actor, ok := caller(cmd); !ok || actor != "agent" {
		return
	}
	app.RecordNoteUse(filepath.Dir(repoDir), id, sess, time.Now())
}

// noReadLogFlag is show's hidden flag for a read cerne runs on its own.
const noReadLogFlag = "no-read-log"

// caller is who ran cmd, as the query and call logs name it: the channel (cli,
// or mcp under jsonExec) and the actor by the resolution the gates use:
// CERNE_ACTOR, or an agent shell's own marker (CLAUDECODE, CURSOR_AGENT,
// COPILOT_CLI, CODEX_THREAD_ID). ok is false under a read-only MCP server,
// which writes nothing, the cache included (F-0530 crit. 8).
func caller(cmd *cobra.Command) (channel, actor string, ok bool) {
	channel, actor = "cli", "human"
	if ctx := cmd.Context(); ctx != nil {
		if readOnly, isMCP := ctx.Value(mcpChannel{}).(bool); isMCP {
			if readOnly {
				return "", "", false
			}
			channel = "mcp"
		}
	}
	if app.AgentEnv() {
		actor = "agent"
	}
	return channel, actor, true
}
