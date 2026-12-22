package cli

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// newNoteFeedbackCmd is local: what a card was shown is in this machine's
// delivery log (F-0710).
func newNoteFeedbackCmd(dir *string) *cobra.Command {
	var helped, noise string
	cmd := &cobra.Command{
		Use:   "feedback <card-id>",
		Short: "Say which notes helped on a concluded card and which were noise",
		Long: "Records, for an implemented or done feature, bug or task, which of the notes shown to its sessions " +
			"helped (changed what you did) and which were noise (nothing to do with the task); leave out one that is " +
			"neither, or that you did not see. 'cerne feature complete' lists the notes. Only a note shown to the card " +
			"on this machine is accepted. A new answer replaces the card's earlier one whole, and 'cerne note show' " +
			"counts them per context.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			id := domain.CanonicalID(args[0])
			h, n := splitInforms(helped), splitInforms(noise)
			if err := app.RecordNoteFeedback(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), id, h, n, time.Now()); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "✓ note feedback recorded on %s: %d helped, %d noise\n", id, len(h), len(n))
			return nil
		},
	}
	cmd.Flags().StringVar(&helped, "helped", "", "comma-separated N- ids that changed what you did")
	cmd.Flags().StringVar(&noise, "noise", "", "comma-separated N- ids that had nothing to do with the task")
	return cmd
}
