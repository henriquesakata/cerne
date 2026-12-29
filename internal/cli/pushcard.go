package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// printCardStatus says, for each card in development whose result this push
// sent, whether it is up to date or what is missing, with the next step
// (F-0771): the agent reads it before its final text. A failure prints nothing.
func printCardStatus(out io.Writer, ctx projCtx, docs []pushedDoc) {
	for _, d := range docs {
		rest, ok := strings.CutPrefix(d.backendRel, "content/features/")
		id, isResult := strings.CutSuffix(rest, "/result.md")
		if !ok || !isResult {
			continue
		}
		if f, err := store.LoadFeature(ctx.repoDir, id); err != nil || f.State != domain.StateInDevelopment {
			continue
		}
		step, err := app.NextStep(ctx.repoDir, ctx.projDir, id)
		if err != nil {
			continue
		}
		status, next := "still missing — ", step.Step
		if step.Command == "cerne feature complete "+id {
			status, next = "result up to date — next: ", step.Step
		}
		if step.Command != "" {
			next += " (run: " + step.Command + ")"
		}
		fmt.Fprintf(out, "%s: %s%s\n", id, status, strings.Join(strings.Fields(next), " "))
	}
}
