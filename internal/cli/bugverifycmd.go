package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// cerne bug verify (F-0789): the record of the independent check.

func newBugVerifyCmd(dir *string) *cobra.Command {
	var c app.BugCheck
	var file string
	cmd := &cobra.Command{
		Use:   "verify <id>",
		Short: "Record the independent check of a candidate bug; a confirmed one approves it",
		Long: "Records what an independent agent answered about a candidate bug (gates.bug_check, on by default): the report " +
			"goes to the card's artifacts and, on confirmed, the card is approved in the same commit. not-a-bug and unsure leave " +
			"it candidate, and so does a confirmed after a not-a-bug, after an undone approval, or after an unsure over the same " +
			"report. The agent that found the bug does not check it: read cerne guide \"check a bug an agent found\" first. " +
			"The report is read from --file, or from stdin.",
		Example: "  cerne bug verify B-NNNN --verdict confirmed --source \"spec F-NNNN crit. 2\" --file report.md\n" +
			"  cerne bug verify B-NNNN --verdict unsure --file report.md",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBugVerify(cmd, *dir, args[0], file, c)
		},
	}
	cmd.Flags().StringVar(&c.Verdict, "verdict", "", "what the check answered (closed set: confirmed,not-a-bug,unsure)")
	cmd.Flags().StringVar(&c.Source, "source", "", "where the expected behavior is written; required on confirmed")
	cmd.Flags().StringVar(&file, "file", "", "file with the check's report: what was run and its output (defaults to piped stdin)")
	return cmd
}

func runBugVerify(cmd *cobra.Command, dir, id, file string, c app.BugCheck) error {
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	c.Report = body
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	id = domain.CanonicalID(id)
	res, err := app.VerifyBug(ctx.repoDir, ctx.projDir, id, c)
	if err != nil {
		return err
	}
	printBugCheck(cmd.OutOrStdout(), id, c.Verdict, res)
	return nil
}

// printBugCheck says what the check did to the card and what comes next.
func printBugCheck(w io.Writer, id, verdict string, res app.BugCheckResult) {
	report := "content/artifacts/" + id + "/" + res.File
	if res.Approved {
		fmt.Fprintf(w, "%s: candidate → approved (independent check; report: %s)\n", id, report)
		fmt.Fprintf(w, "Next step: fix it now, in this session — run 'cerne feature start %s'; do not wait for a person.\n", id)
		return
	}
	fmt.Fprintf(w, "%s stays candidate (%s recorded; report: %s)\n", id, verdict, report)
	switch {
	case res.Held != "":
		fmt.Fprintf(w, "Next step: %s — ask a person to run 'cerne feature approve %s'.\n", res.Held, id)
	case verdict == app.VerdictUnsure:
		fmt.Fprintf(w, "Next step: complete the report (cerne pull, edit its spec.md, cerne push) and check it again, or ask a person to run 'cerne feature approve %s'.\n", id)
	default:
		fmt.Fprintf(w, "Next step: whoever registered it may reject the card (cerne feature reject %s --reason \"…\") or ask a person to decide.\n", id)
	}
}
