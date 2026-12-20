package cli

import (
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/project"
)

// recordToolCalls logs the tool calls of the turn the Stop hook ends, per
// agent and tool, from the one turn scan the reminders share (F-0684). Silent
// on any error: a hook never fails because of a log (N-0021).
func recordToolCalls(cacheDir string, in hookInput) {
	calls, err := cost.TurnToolList(in.TranscriptPath)
	if err != nil {
		return
	}
	app.RecordToolCalls(cacheDir, time.Now().UTC(), in.SessionID, calls)
}

// recordActiveStopToolCalls records the calls of a turn that a Stop hook's own
// reminder continued (stop_hook_active). The hook says nothing there (F-0294),
// but without this the continuation's calls would never be counted: the next
// typed prompt starts a new turn. Same gates as the main path: Claude Code's
// main session, this project's own clone, the layer that delivers.
func recordActiveStopToolCalls(in hookInput, format string) {
	if format == "copilot" || in.cursor() || in.AgentID != "" || in.TranscriptPath == "" || !deliversContext(format) {
		return
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil || !cloneIsOurs(cfg, projDir) { // F-0434
		return
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil || layerGate(cacheDir, in, format) { // F-0625
		return
	}
	recordToolCalls(cacheDir, in)
}
