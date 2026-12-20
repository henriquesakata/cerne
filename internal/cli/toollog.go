package cli

import (
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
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
