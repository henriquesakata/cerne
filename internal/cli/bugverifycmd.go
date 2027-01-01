package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// cerne bug verify (F-0789): the record of the independent check.

func newBugVerifyCmd(dir *string) *cobra.Command {
	var c app.BugCheck
	var file string
	var start bool
	cmd := &cobra.Command{
		Use:   "verify <id>",
		Short: "Record the independent check of a candidate bug; a confirmed one approves it",
		Long: "Records what an independent agent answered about a candidate bug (gates.bug_check, on by default): the report " +
			"goes to the card's artifacts and, on confirmed, the card is approved in the same commit. not-a-bug and unsure leave " +
			"it candidate, and so does a confirmed after a not-a-bug, after an undone approval, or after an unsure over the same " +
			"report. One not-a-bug takes a second vote from another fresh agent; two, or one naming the card that handles it " +
			"(--handled-by), let an agent reject the bug; checks that disagree, or two unsure, go to a person. The same report " +
			"is not recorded twice. The agent that found the bug does not check it: read cerne guide \"check a bug an agent found\" first. " +
			"The report is read from --file, or from stdin. " +
			"Before you start the agent, --start announces the check, so the board shows it is running: it reads no input and records no answer.",
		Example: "  cerne bug verify B-NNNN --start\n" +
			"  cerne bug verify B-NNNN --verdict confirmed --source \"spec F-NNNN crit. 2\" --file report.md\n" +
			"  cerne bug verify B-NNNN --verdict not-a-bug --handled-by F-NNNN --file report.md\n" +
			"  cerne bug verify B-NNNN --verdict unsure --file report.md",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if start {
				return startKind{app.KindBugCheck, "an agent is checking whether the bug exists", app.ErrBugCheck, app.StartBugCheck}.run(cmd, *dir, args[0])
			}
			return runBugVerify(cmd, *dir, args[0], file, c)
		},
	}
	cmd.Flags().StringVar(&c.Verdict, "verdict", "", "what the check answered (closed set: confirmed,not-a-bug,unsure)")
	cmd.Flags().StringVar(&c.Source, "source", "", "where the expected behavior is written; required on confirmed")
	cmd.Flags().StringVar(&c.HandledBy, "handled-by", "", "on not-a-bug: the card that already handles the defect; an agent may then reject the bug with no second vote")
	cmd.Flags().BoolVar(&start, "start", false, "announce that you are starting the checking agent; takes no other option of the answer")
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
	printBugCheck(cmd.OutOrStdout(), ctx, id, c.Verdict, res)
	return nil
}

// printBugCheck says what the check did to the card and what comes next: on a
// card it left candidate, the step cerne next <id> gives (F-0802).
func printBugCheck(w io.Writer, ctx projCtx, id, verdict string, res app.BugCheckResult) {
	report := "content/artifacts/" + id + "/" + res.File
	if res.Approved {
		fmt.Fprintf(w, "%s: candidate → approved (independent check; report: %s)\n", id, report)
		fmt.Fprintf(w, "Next step: fix it now, in this session — run 'cerne feature start %s'; do not wait for a person.\n", id)
		return
	}
	fmt.Fprintf(w, "%s stays candidate (%s recorded; report: %s)\n", id, verdict, report)
	st, err := cardNextStep(ctx, id)
	if err != nil { // the check is recorded: fail open
		fmt.Fprintf(w, "Next step: run 'cerne next %s'.\n", id)
		return
	}
	if !strings.Contains(st.Step, res.Held) { // the step is about the spec
		fmt.Fprintf(w, "The confirmed does not approve it: %s.\n", res.Held)
	}
	fmt.Fprintf(w, "Next step: %s.\n", st.Step)
	if st.Command != "" {
		fmt.Fprintf(w, "run: %s\n", st.Command)
	}
}
