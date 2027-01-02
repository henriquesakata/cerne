package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// --start of the two commands that record what an agent answered (F-0821).

// startKind is what --start announces for one of the two commands.
type startKind struct {
	kind, shows string
	refusal     error
	announce    func(repoDir, projDir, id string) error
}

// answerFlags describe an answer, so --start takes none of them.
var answerFlags = []string{"verdict", "file", "source", "handled-by", "spec-changed", "reversible", "structural", "why"}

// run reads no input. The announcement is optional, so every failure says the
// agent may be started anyway.
func (k startKind) run(cmd *cobra.Command, dir, id string) error {
	id = domain.CanonicalID(id)
	if err := k.write(cmd, dir, id); err != nil {
		return fmt.Errorf("%w — nothing was announced, and the agent may be started anyway", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: announced. The card shows \"%s\" until the answer is recorded, for 4 h at most.\n"+
		"Start the agent now%s; when it answers, record it with: %s\n", id, k.shows, app.HandOver(k.kind), app.AnswerCommand(k.kind, id))
	return nil
}

func (k startKind) write(cmd *cobra.Command, dir, id string) error {
	for _, name := range answerFlags {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("%w: --start announces that the agent is starting and takes no --%s, which describes its answer", k.refusal, name)
		}
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	return k.announce(ctx.repoDir, ctx.projDir, id)
}
