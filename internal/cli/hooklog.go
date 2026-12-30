package cli

import (
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/version"
)

// hookRun is the command Execute is running: when it started and whether a
// line of the hook log was written for it (F-0805).
var hookRun struct {
	start  time.Time
	logged bool
}

// hookMillis is how long the running command has taken, at least 1 ms; 0
// outside Execute, where nothing was measured.
func hookMillis() int {
	if hookRun.start.IsZero() {
		return 0
	}
	return int(max(callClock().Sub(hookRun.start).Milliseconds(), 1))
}

// hookCacheDir is where the hook log of the project at dir goes; false outside
// a project and for another backend's clone (F-0434).
func hookCacheDir(dir string) (string, bool) {
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil || !cloneIsOurs(cfg, projDir) {
		return "", false
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	return cacheDir, err == nil
}

// recordHook logs what a hook just handed the agent (F-0668): its size and
// the notes in it, never the text. Silent on any failure (N-0021).
func recordHook(dir string, in hookInput, format string, rec app.HookRecord) {
	if !deliversContext(format) || rec.Bytes <= 0 {
		return
	}
	rec.Millis = hookMillis() // before the reads below: the text is out
	rec.Measures, rec.Version = hookMeasures(telemetry.Read()), version.Short()
	cacheDir, ok := hookCacheDir(dir)
	if !ok {
		return
	}
	if p := rec.Parts; p != nil { // Other is the rest, so the parts add up to Bytes
		p.Other = max(0, rec.Bytes-(p.Rules+p.Work+p.Handoffs+p.Guide+p.Channel))
	}
	rec.Session, rec.TS = in.SessionID, time.Now()
	app.RecordHook(cacheDir, rec)
	hookRun.logged = true
}

// hookMeasures is m without what only a pull or a push says of itself.
func hookMeasures(m *telemetry.Measures) *telemetry.Measures {
	if m != nil {
		m.NoEffect = nil
	}
	return m
}

// recordSlowHook logs a hook run of 1 s or more that handed over nothing
// (F-0805): the agent waited for it all the same. Silent on any failure.
func recordSlowHook(cmd *cobra.Command, args []string, took time.Duration, measures *telemetry.Measures) {
	defer func() { _ = recover() }()
	if hookRun.logged || took < time.Second || cmd == nil {
		return
	}
	name := hookOf(cmd)
	if name == "" {
		return
	}
	dir, ok := dirArg(cmd, args)
	if !ok {
		dir = "."
	} else if project.RequireConfigAt(dir) != nil { // --dir never climbs (F-0354)
		return
	}
	cacheDir, ok := hookCacheDir(dir)
	if !ok {
		return
	}
	app.RecordHook(cacheDir, app.HookRecord{TS: time.Now(), Hook: name, Millis: int(took.Milliseconds()),
		Version: version.Short(), Measures: hookMeasures(measures)})
}

// hookOf is the hook log's name for the hook cmd runs, the subcommand's own
// where no line has one; "" for what is no hook run: any other command, the
// installer and the detached refreshes.
func hookOf(cmd *cobra.Command) string {
	sub, ok := strings.CutPrefix(cmd.CommandPath(), cmd.Root().Name()+" hook ")
	if !ok {
		return ""
	}
	switch sub {
	case "install", "refresh-clone", "refresh-base":
		return ""
	case "bind-work":
		return app.HookBind
	case "work-gate", "lifecycle-reminder":
		return app.HookGate
	case "stop-check":
		return app.HookStop
	case "prompt-notes":
		return app.HookRequestNotes
	case "session-context":
		return app.HookSessionStart
	case "subagent-context":
		return app.HookSubagent
	case "channel":
		if f := cmd.Flag("point"); f != nil && strings.HasPrefix(f.Value.String(), "subagent") {
			return app.HookSubagent
		}
		return app.HookSessionStart
	}
	return sub // tool-notes, provenance, precompact and the rest
}
