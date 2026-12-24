package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/version"
)

// completeDream asks the model and says what it consumed, or why that is not
// known (F-0731).
func completeDream(ctx context.Context, prov llm.Provider, mode, prompt string) (string, app.DreamRun, error) {
	run := app.DreamRun{Version: version.Short(), Mode: mode}
	metered, ok := prov.(llm.UsageCompleter)
	if !ok {
		reply, err := prov.Complete(ctx, prompt)
		run.Unmeasured = "the mode " + mode + " does not report token usage"
		return reply, run, err
	}
	reply, u, err := metered.CompleteUsage(ctx, prompt)
	if u.InputTokens+u.OutputTokens == 0 {
		run.Unmeasured = "the provider reported no token usage"
	} else {
		run.Model, run.InputTokens, run.OutputTokens = u.Model, u.InputTokens, u.OutputTokens
	}
	return reply, run, err
}

// carryDreamPass is app.CarryDreamPass for an agent's session; a person at a
// terminal opens no work. A failure is said and the pass goes on, unmeasured.
func carryDreamPass(cmd *cobra.Command, ctx projCtx, notes bool, prev app.DreamCarrier) (app.DreamCarrier, string) {
	sess := app.CurrentSession()
	if sess == "" {
		return app.DreamCarrier{}, ""
	}
	got, line, err := app.CarryDreamPass(ctx.repoDir, ctx.projDir, sess, notes, prev)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: the cost of this pass will not be measured: %v\n", err)
	}
	return got, line
}

// closeDreamWork closes the work the pass opened, which records its cost. A
// failure never undoes the collection.
func closeDreamWork(cmd *cobra.Command, ctx projCtx, c app.DreamCarrier) {
	if c.Work == "" || c.Shared {
		return
	}
	// The pass file is the project's: another session may be collecting.
	if owner, err := app.StartedSession(ctx.repoDir, c.Work); err != nil || owner != app.CurrentSession() {
		fmt.Fprintf(cmd.OutOrStdout(), "%s was opened by another session and stays open: 'cerne work done %s' records its cost.\n", c.Work, c.Work)
		return
	}
	got, err := app.FinishWork(ctx.repoDir, ctx.projDir, c.Work, "", false, "")
	switch {
	case err != nil:
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s was not closed: %v — close it with 'cerne work done %s'\n", c.Work, err, c.Work)
	case !got.AlreadyDone:
		fmt.Fprintf(cmd.OutOrStdout(), "%s closed: %s\n", c.Work, got.CostLine)
	}
}

// delegatedRun is the run of the pass c carries, pass naming it when it can be
// collected more than once.
func delegatedRun(c app.DreamCarrier, pass string) app.DreamRun {
	run := app.DreamRun{Version: version.Short(), Mode: string(llm.ModeDelegation)}
	run.Work, run.Shared, run.Pass = c.Work, c.Shared, pass
	return run
}
