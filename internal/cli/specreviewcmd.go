package cli

import (
	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// cerne spec review (F-0785): the record of an agent's spec critic.

func newSpecReviewCmd() *cobra.Command {
	var round app.SpecReviewRound
	var dir, file string
	var start bool
	cmd := &cobra.Command{
		Use:   "review <id>",
		Short: "Record the round of the spec critic you ran",
		Long: "Records what a fresh-context critic answered about a card's spec: the findings go to the card's artifacts, " +
			"stamped with the date, the verdict and the fingerprint of the backend's spec, and cerne feature approve --check " +
			"and the card page show it. cerne runs no critic and calls no model: run the critic first (cerne guide \"spec review\"). " +
			"Under gates.approve = review (the default), an approve verdict on the current text approves a feature or epic " +
			"a person asked for in the same write, unless it is on hold or an impediment is left: the answer says which. " +
			"The critic also answers whether the change can be undone (--reversible yes|no) and whether it changes the architecture or " +
			"the structure (--structural yes|no): the review approves only with yes and no, anything else waits for a person, with --why " +
			"(cerne guide \"approval by impact\"). " +
			"Pass --spec-changed when the critic read a text the spec no longer has. The findings are read from --file, or from stdin. " +
			"Before you start the critic, --start announces the read, so the board shows it is running: it reads no input and records no round.",
		Example: "  cerne spec review F-NNNN --start\n" +
			"  cerne spec review F-NNNN --verdict approve --reversible yes --structural no --file findings.md\n" +
			"  cerne spec review F-NNNN --verdict approve --reversible no --structural no --why \"it deletes data\" --file findings.md\n" +
			"  cerne spec review F-NNNN --verdict request-changes --spec-changed --file findings.md",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if start {
				return startKind{app.KindSpecReview, "a critic is reading the spec", app.ErrSpecReview, app.StartSpecReview}.run(cmd, dir, args[0])
			}
			return runSpecReview(cmd, dir, args[0], file, round)
		},
	}
	cmd.Flags().StringVar(&round.Verdict, "verdict", "", "what the critic concluded (closed set: approve,request-changes)")
	cmd.Flags().StringVar(&round.Reversible, "reversible", "", "the critic's answer: can the change be undone later? (closed set: yes,no)")
	cmd.Flags().StringVar(&round.Structural, "structural", "", "the critic's answer: does it change the architecture or the project's structure? (closed set: yes,no)")
	cmd.Flags().StringVar(&round.Why, "why", "", "the critic's reason, up to 300 characters; required when an answer leaves the approval to a person")
	cmd.Flags().StringVar(&file, "file", "", "file with the critic's findings (defaults to piped stdin)")
	cmd.Flags().BoolVar(&start, "start", false, "announce that you are starting the critic; takes no other option of the answer")
	cmd.Flags().BoolVar(&round.Earlier, "spec-changed", false, "the critic read a text the spec no longer has")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return verbs.MarkLifecycle(cmd) // an approve may ride it: not the Backlog chat's (F-0810)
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
	res, err := app.RecordSpecReview(ctx.repoDir, ctx.projDir, id, round)
	if err != nil {
		return err
	}
	recordedReview(cmd.OutOrStdout(), ctx, id, round.Verdict, res)
	return nil
}
