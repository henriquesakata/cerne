package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

// The commands of a candidate for a linked base (F-0767).

func newNoteCandidateCmd(dir *string) *cobra.Command {
	var base string
	var clear bool
	cmd := &cobra.Command{
		Use:   "candidate <id> --for <base>",
		Short: "Mark an active note as a candidate for a linked base (--clear removes the mark)",
		Long: "Marks an active note as a rule that would serve every project of a linked base (F-0767): one that names no " +
			"file, screen or data of this project alone. The mark stays here and the note stays in force; nothing is " +
			"written to the base. An agent may mark. A person promotes it with 'cerne note promote <id> --to <base>'; " +
			"'cerne note list --candidate' lists the ones waiting.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (base == "") != clear {
				return fmt.Errorf("provide --for <base> or --clear, one of them")
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			n, err := app.MarkCandidate(ctx.repoDir, ctx.projDir, args[0], base)
			if err != nil {
				return err
			}
			if n.CandidateFor == nil {
				fmt.Fprintf(cmd.OutOrStdout(), "%s is no candidate.\n", n.ID)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s is a candidate for %s: a person promotes it with 'cerne note promote %s --to %s'.\n", n.ID, base, n.ID, base)
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "for", "", "name of the linked base")
	cmd.Flags().BoolVar(&clear, "clear", false, "remove the mark")
	return cmd
}
