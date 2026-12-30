package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// cerne spec review (F-0785): the record of an agent's spec critic.

func newSpecReviewCmd() *cobra.Command {
	var round app.SpecReviewRound
	var dir, file string
	cmd := &cobra.Command{
		Use:   "review <id>",
		Short: "Record the round of the spec critic you ran",
		Long: "Records what a fresh-context critic answered about a card's spec: the findings go to the card's artifacts, " +
			"stamped with the date, the verdict and the fingerprint of the backend's spec, and cerne feature approve --check " +
			"and the card page show it. cerne runs no critic and calls no model: run the critic first (cerne guide \"spec review\"). " +
			"Pass --spec-changed when the critic read a text the spec no longer has. The findings are read from --file, or from stdin.",
		Example: "  cerne spec review F-NNNN --verdict approve --file findings.md\n" +
			"  cerne spec review F-NNNN --verdict request-changes --spec-changed --file findings.md",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSpecReview(cmd, dir, args[0], file, round)
		},
	}
	cmd.Flags().StringVar(&round.Verdict, "verdict", "", "what the critic concluded (closed set: approve,request-changes)")
	cmd.Flags().StringVar(&file, "file", "", "file with the critic's findings (defaults to piped stdin)")
	cmd.Flags().BoolVar(&round.Earlier, "spec-changed", false, "the critic read a text the spec no longer has")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

func runSpecReview(cmd *cobra.Command, dir, id, file string, round app.SpecReviewRound) error {
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	round.Findings = body
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	id = domain.CanonicalID(id)
	name, err := app.RecordSpecReview(ctx.repoDir, ctx.projDir, id, round)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: spec review recorded, verdict %s (content/artifacts/%s/%s)\n", id, round.Verdict, id, name)
	return nil
}
