package cli

import (
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/verbs"
	"github.com/henriquesakata/cerne/internal/version"
)

// classed is an exit whose text stays msg and that matches is by errors.Is:
// the command keeps what it prints and gains its call class (F-0665).
type classed struct {
	msg string
	is  error
}

func (e classed) Error() string { return e.msg }
func (e classed) Unwrap() error { return e.is }

// classifyCall is the class of a failed command (F-0591) and, for an unknown
// command or flag, the word cerne did not recognize and the suggestion it gave.
// It reads the error cobra or cerne returned, never its text; since F-0665 a
// known sentinel names the reason (findings, duplicate, conflict, not-found,
// stale-approval) instead of falling into other.
func classifyCall(cmd *cobra.Command, err error) (class, word, suggestion string) {
	var unknownCmd *unknownCommandError
	var unknownFlag *pflag.NotExistError
	var badValue *pflag.InvalidValueError
	var noValue *pflag.ValueRequiredError
	var badSyntax *pflag.InvalidSyntaxError
	var badArgs *argsError
	err = app.Refusals(err)[0] // F-0775: a list takes the class of its first problem
	switch {
	case errors.Is(err, app.ErrHumanGate), errors.Is(err, verbs.ErrLifecycleDenied):
		return app.CallHumanGate, "", ""
	case errors.Is(err, domain.ErrGateSpecRequired), errors.Is(err, domain.ErrGatePlanRequired), errors.Is(err, domain.ErrGateResultRequired):
		return app.CallGateDocument, "", ""
	case errors.Is(err, app.ErrFindings):
		return app.CallFindings, "", ""
	case errors.Is(err, app.ErrSimilarExists), errors.Is(err, app.ErrDuplicateTitle):
		return app.CallDuplicate, "", ""
	case errors.Is(err, app.ErrConflict), errors.Is(err, app.ErrContentConflict), errors.Is(err, app.ErrIdeaStale):
		return app.CallConflict, "", ""
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrUnknownIDPrefix), errors.Is(err, ErrUnknownIDPrefix),
		errors.Is(err, app.ErrParentNotFound), errors.Is(err, app.ErrFixesNotFound), errors.Is(err, app.ErrLogWorkNotFound):
		return app.CallNotFound, "", ""
	case errors.Is(err, app.ErrApprovalStale):
		return app.CallStaleApproval, "", ""
	case errors.As(err, &unknownCmd):
		return app.CallUnknownCommand, commandWord(unknownCmd.word), unknownCmd.suggestion
	case errors.As(err, &unknownFlag):
		// The name only: the shorthand group or an =value may carry a secret.
		if unknownFlag.GetSpecifiedShortnames() != "" {
			return app.CallUnknownFlag, "-" + commandWord(unknownFlag.GetSpecifiedName()), ""
		}
		return app.CallUnknownFlag, "--" + commandWord(unknownFlag.GetSpecifiedName()), ""
	case errors.As(err, &badValue), errors.As(err, &noValue), errors.As(err, &badSyntax), errors.As(err, &badArgs):
		return app.CallBadArgs, "", ""
	}
	// A required flag or a flag group cobra refused: its checks print nothing,
	// so they are asked again.
	// ponytail: a pre-run refusal (no project at --dir) that also lacks a
	// required flag reads as bad-args; type cobra's errors if that ever misleads.
	if cmd != nil && (cmd.ValidateRequiredFlags() != nil || cmd.ValidateFlagGroups() != nil) {
		return app.CallBadArgs, "", ""
	}
	return app.CallOther, "", ""
}

// wordShape is what a command or flag name looks like; an unknown word of any
// other shape (an id, free text, a pasted token) is a value, never logged
// (N-0191).
var wordShape = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// commandWord is w when it has the shape of a command or flag name, else <arg>.
func commandWord(w string) string {
	if wordShape.MatchString(w) {
		return w
	}
	return "<arg>"
}

// Execute runs root on args, then appends the call to the project's call log
// (F-0591). The error is root's own, untouched: the log never changes the exit
// code.
func Execute(root *cobra.Command, args []string) error {
	root.SetArgs(args)
	written := countOutput(root)
	start := callClock()
	hookRun.start, hookRun.logged = start, false
	defer func() { hookRun.start = time.Time{} }()
	meter := telemetry.StartMeter()
	defer keepEvents(root, args)()
	cmd, err := root.ExecuteC()
	measures := meter.Stop()
	took := callClock().Sub(start)
	recordCall(cmd, err, args, took, written.Load(), &measures)
	recordSlowHook(cmd, args, took, &measures)
	openQueue(cmd, args)
	return err
}

// recordCall appends the command that just ended to the call log of its
// project: the path, the flag names, never a value. It prints nothing and
// never fails nor panics (N-0021); outside a project there is no log. args is
// the command line, read only for a --dir cobra never parsed.
func recordCall(cmd *cobra.Command, err error, args []string, took time.Duration, written int64, measures *telemetry.Measures) {
	defer func() { _ = recover() }()
	if cmd == nil {
		return
	}
	path := strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().CommandPath()))
	first, _, _ := strings.Cut(path, " ")
	switch first {
	case "hook", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
		return // the harness's calls, not the agent's
	case "help":
		return // reading the help is not a call
	}
	if f := cmd.Flags().Lookup("help"); f != nil && f.Changed {
		return
	}
	if err == nil && (path == "" || !verbs.IsVerb(cmd)) {
		return // bare cerne or a group printed its help (or --version)
	}
	channel, actor, ok := caller(cmd)
	if !ok {
		return
	}
	cacheDir := callCacheDir(cmd, args)
	if cacheDir == "" {
		return
	}
	rec := app.CallRecord{TS: time.Now(), Command: path, Channel: channel, Actor: actor, OK: err == nil, Session: app.ClaudeSession(),
		Millis: max(took.Milliseconds(), 1), Bytes: written, Background: os.Getenv(project.BackgroundEnv) != "",
		Version: version.Short(), Measures: measures}
	if measures != nil && path != "pull" && path != "push" && path != "sync" {
		measures.NoEffect = nil // said by a pull or a push another command ran inside it
	}
	cmd.Flags().Visit(func(f *pflag.Flag) { rec.Flags = append(rec.Flags, f.Name) })
	if err != nil {
		rec.Class, rec.Word, rec.Suggestion = classifyCall(cmd, err)
	}
	app.RecordCall(cacheDir, rec)
}

// callCacheDir is the cache of the project the command ran in: the --dir it
// was given, which never climbs (F-0354), or the working directory's; "" when
// there is none.
func callCacheDir(cmd *cobra.Command, args []string) string {
	start, err := os.Getwd()
	if dir, ok := dirArg(cmd, args); ok {
		start, err = dir, project.RequireConfigAt(dir)
	}
	if err != nil {
		return ""
	}
	dir, err := project.CacheDirAt(start)
	if err != nil {
		return ""
	}
	return dir
}

// dirArg is the --dir of the command line: the parsed flag, or, when a flag
// error stopped cobra before it, the raw --dir before any "--".
func dirArg(cmd *cobra.Command, args []string) (string, bool) {
	if f := cmd.Flag("dir"); f != nil && f.Changed {
		return f.Value.String(), true
	}
	for i, a := range args {
		switch {
		case a == "--":
			return "", false
		case a == "--dir" && i+1 < len(args):
			return args[i+1], true
		case strings.HasPrefix(a, "--dir="):
			return strings.TrimPrefix(a, "--dir="), true
		}
	}
	return "", false
}

// countWriter counts what a command writes on one of its streams (F-0781).
type countWriter struct {
	w io.Writer
	n *atomic.Int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n.Add(int64(n))
	return n, err
}

// countOutput puts a byte counter around root's output and error streams.
func countOutput(root *cobra.Command) *atomic.Int64 {
	n := new(atomic.Int64)
	root.SetOut(&countWriter{root.OutOrStdout(), n})
	root.SetErr(&countWriter{root.ErrOrStderr(), n})
	return n
}

// underCount is what a counted stream writes to; w itself when it is not one.
func underCount(w io.Writer) io.Writer {
	if c, ok := w.(*countWriter); ok {
		return c.w
	}
	return w
}

// forChild is the writer to hand a child process for the stream w: the file
// itself when w only counts over one, so the child still sees its terminal
// (its bytes are then not counted), else w.
func forChild(w io.Writer) io.Writer {
	if f, ok := underCount(w).(*os.File); ok {
		return f
	}
	return w
}

// callClock times a command for its call log line.
var callClock = time.Now
