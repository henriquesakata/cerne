package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// newFeatureDeliverCmd is the post-hoc delivery capture (F-0179): the
// definitive commit SHA often only exists after the MR's squash-merge, past
// the complete — this records it without touching state or documents.
func newFeatureDeliverCmd(dir *string) *cobra.Command {
	var commit, mr string
	var replace bool
	cmd := &cobra.Command{
		Use:   "deliver <id>",
		Short: "Record the delivery commit/MR links on a feature (post-hoc)",
		Example: "  # after the MR merges, link the definitive commit to the feature\n" +
			"  cerne feature deliver F-0042 --commit 1a2b3c4 --mr https://gitlab.com/org/repo/-/merge_requests/7\n" +
			"  # bare SHA needs [delivery] commit_url = \"https://…/{sha}\" in .cernerc; a full URL always works\n" +
			"  # a second PR of the same delivery is added to the first; a PR recorded by mistake is corrected with --replace\n" +
			"  cerne feature deliver F-0042 --mr https://github.com/org/repo/pull/8 --replace",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if commit == "" && mr == "" {
				return fmt.Errorf("nothing to record: pass --commit and/or --mr")
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			d, err := app.ResolveDelivery(ctx.cfg, commit, mr)
			if err != nil {
				return err
			}
			// --replace records exactly what the command carries: no PR is
			// looked up for the commit.
			if !replace {
				if line := app.DiscoverPR(ctx.cfg, ctx.projDir, args[0], &d); line != "" {
					fmt.Fprintln(cmd.ErrOrStderr(), line)
				}
			}
			if err := app.SetFeatureDelivery(ctx.repoDir, ctx.projDir, args[0], d, replace); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s delivery recorded", args[0])
			if d.CommitURL != "" {
				fmt.Fprintf(cmd.OutOrStdout(), " — commit %s", d.CommitURL)
			}
			if d.MRURL != "" {
				fmt.Fprintf(cmd.OutOrStdout(), " — mr %s", d.MRURL)
			}
			fmt.Fprintln(cmd.OutOrStdout())
			if f, err := store.LoadFeature(ctx.repoDir, args[0]); err == nil {
				// Only an implemented feature's result carries the block.
				if line := app.DeliveryLine(f, f.State == domain.StateImplemented); line != "" {
					fmt.Fprintln(cmd.OutOrStdout(), line)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&commit, "commit", "", "delivery commit: full URL, or bare SHA resolved via [delivery] commit_url")
	cmd.Flags().StringVar(&mr, "mr", "", "delivery MR/PR: full URL, or #<n>/!<n> resolved via [delivery] pr_url")
	cmd.Flags().BoolVar(&replace, "replace", false, "replace the recorded commits (with --commit) or PRs (with --mr) instead of adding to them; a kind not given stays as it is")
	return verbs.MarkLifecycle(cmd)
}
