package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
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

// linkedNoteRule tells the agent when to mark a note (crit. 3), in every text
// cerne builds that asks it to record knowledge; "" without a linked base, so
// those texts stay as they were. Every session pays for it: one line.
func linkedNoteRule(projDir string) string {
	bases, err := project.LinkedBases(projDir)
	if err != nil || len(bases) == 0 {
		return ""
	}
	return fmt.Sprintf("\n- LINKED BASE: a note whose rule names no file, screen or data of this project alone serves its bases too: mark it ('cerne note new --candidate-for %[1]s', or 'cerne note candidate <id> --for %[1]s'); a person promotes it.", bases[0].Name)
}

// promoteTags are the marks of a 'note list' line.
func promoteTags(projDir string, n store.Note) []string {
	var tags []string
	if r := n.CandidateFor; r != nil {
		tags = append(tags, "candidate for "+app.BaseRefLabel(projDir, *r))
	}
	if r := n.PromotedTo; r != nil {
		tags = append(tags, "promoted to "+app.BaseRefLabel(projDir, *r))
	}
	return tags
}

// printPromoteRefs is what a shown note says of linked bases, under today's
// names (crit. 10).
func printPromoteRefs(w io.Writer, projDir string, n store.Note) {
	for _, line := range promoteLines(projDir, n) {
		fmt.Fprintln(w, line)
	}
}

func promoteLines(projDir string, n store.Note) []string {
	var lines []string
	if r := n.CandidateFor; r != nil {
		lines = append(lines, "candidate for: "+app.BaseRefLabel(projDir, *r))
	}
	if r := n.PromotedTo; r != nil {
		lines = append(lines, "promoted to: "+app.BaseRefLabel(projDir, *r))
	}
	if r := n.Origin; r != nil {
		lines = append(lines, fmt.Sprintf("origin: %s of %s, branch %s", r.ID, r.Backend, r.Branch))
	}
	return lines
}

// withLinked adds promoteLines to the note 'show' renders.
func withLinked(entity any, projDir string) any {
	shown, ok := entity.(noteShow)
	if !ok {
		n, isNote := entity.(store.Note)
		if !isNote {
			return entity
		}
		shown = noteShow{Note: n}
	}
	if shown.Linked = promoteLines(projDir, shown.Note); shown.Linked == nil {
		return entity
	}
	return shown
}
