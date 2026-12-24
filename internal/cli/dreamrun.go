package cli

import (
	"context"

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

// delegatedDreamRun is the run of an answer an agent wrote into files.
func delegatedDreamRun() app.DreamRun {
	return app.DreamRun{Version: version.Short(), Mode: string(llm.ModeDelegation)}
}
