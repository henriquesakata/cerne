package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

// newEpicCoverageCmd is `cerne epic coverage <id>` (F-0598): informative, it
// exits 0 with open criteria.
func newEpicCoverageCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "coverage <id>",
		Short: "Check each criterion of an epic against its proof: cited children, state, PRs, Gauntlet rounds, test marks",
		Long: "Prints every numbered criterion of the epic's spec with the verdict 'cerne lint' and 'cerne feature complete' give it " +
			"(covered or open, and why), the children it cites with their state, delivery PRs, Gauntlet rounds and test marks, " +
			"the epic's own marks or the manual dispensation, the totals and the children no criterion cites. Offline: the PRs come " +
			"from the cards, the forge is never asked. Read-only; exits 0 even with an open criterion.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			rep, err := app.EpicCoverage(ctx.repoDir, ctx.projDir, args[0])
			if err != nil {
				return err
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(rep)
			}
			writeEpicCoverage(cmd.OutOrStdout(), rep)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output (the same criteria and totals)")
	return cmd
}

// writeEpicCoverage is the text of the coverage: one line per criterion, then
// its proof, one indented line each. The epic's result draft carries the same
// text (F-0598 crit. 6).
func writeEpicCoverage(w io.Writer, rep app.EpicCoverageReport) {
	for _, c := range rep.Criteria {
		fmt.Fprintf(w, "criterion %d  %s  %s\n", c.N, c.Verdict, c.Text)
		if c.Why != "" {
			fmt.Fprintf(w, "    why: %s\n", c.Why)
		}
		for _, k := range c.Cited {
			fmt.Fprintln(w, "    "+coverageChildLine(rep.Epic, k, len(c.Marks) > 0))
		}
		for _, m := range c.Marks {
			fmt.Fprintf(w, "    test: %s (%s crit. %d)\n", m, rep.Epic, c.N)
		}
		if c.Manual {
			fmt.Fprintln(w, "    (manual verification)")
		}
	}
	fmt.Fprintf(w, "total: %d covered, %d open\n", rep.Covered, rep.Open)
	fmt.Fprintf(w, "children no criterion cites: %s\n", cmp.Or(strings.Join(rep.Uncited, ", "), "none"))
}

func coverageChildLine(epic string, k app.CoverageChild, epicMarked bool) string {
	if k.NotChild {
		line := k.ID + " is not a child of " + epic
		if epicMarked {
			line += " (ignored: the epic's own mark covers it)"
		}
		return line
	}
	prs := "no PR"
	switch len(k.PRs) {
	case 0:
	case 1:
		prs = "PR " + k.PRs[0]
	default:
		prs = "PRs " + strings.Join(k.PRs, ", ")
	}
	var rounds []string
	for _, r := range k.Rounds {
		n := fmt.Sprintf("round %d", r.N)
		if r.N == 0 {
			n = "unnumbered round"
		}
		rounds = append(rounds, n+" "+cmp.Or(r.Outcome, "unread"))
	}
	none := "no round recorded"
	if k.Exempt {
		none = "exempt"
	}
	tests := fmt.Sprintf("tests: %d/%d marked, %d manual", k.Tested, k.Criteria, k.Manual)
	if k.Bug {
		tests = "regression test: none"
		if k.BugMarks > 0 {
			tests = fmt.Sprintf("regression test: %d marks", k.BugMarks)
		}
	}
	if k.Skipped != "" {
		tests += "  " + k.Skipped
	}
	return fmt.Sprintf("%s %s  %s  Gauntlet: %s  %s", k.ID, k.State, prs, cmp.Or(strings.Join(rounds, ", "), none), tests)
}
