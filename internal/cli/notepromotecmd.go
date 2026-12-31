package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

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
	return linkedNoteLine(bases[0].Name)
}

// linkedNoteLine is the rule of a project linked to the base name.
func linkedNoteLine(name string) string {
	return fmt.Sprintf("\n- LINKED BASE: a note whose rule names no file, screen or data of this project alone serves its bases too: mark it ('cerne note new --candidate-for %[1]s', or 'cerne note candidate <id> --for %[1]s'); a person promotes it.", name)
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

// withLinked adds promoteLines to the note 'show' renders, a linked base's too.
func withLinked(entity any, projDir string, ofBase bool) any {
	shown, ok := entity.(noteShow)
	if !ok {
		n, isNote := entity.(store.Note)
		if !isNote {
			return entity
		}
		shown = noteShow{Note: n}
	}
	if ofBase {
		markOtherBackends(shown.Note)
	}
	if shown.Linked = promoteLines(projDir, shown.Note); shown.Linked == nil {
		return entity
	}
	return shown
}

// promoteInteractive reports whether promote may ask; a variable so tests force
// either answer.
var promoteInteractive = stdinIsInteractive

type promoteOpts struct {
	to, as             string
	force, yes, dryRun bool
}

func newNotePromoteCmd(dir *string) *cobra.Command {
	var o promoteOpts
	cmd := &cobra.Command{
		Use:   "promote <id>... --to <base>",
		Short: "Take notes to a linked base, where every project that links it reads them (a person's act)",
		Long: "Promotes notes of this project to a linked base (F-0767). A table comes first: for each note, what happens " +
			"in the base, the closest note there, what happens here, what does not go (triggers, checks, forbidden " +
			"words and links speak of this project), the ids that go with origin: before them, the files and images only this project can open, and every " +
			"reason against it. Then it asks. The base's note takes the title, text, gist, questions and tags, with " +
			"where it came from, and is in force at once. An id of this project goes as origin:N-0006, one " +
			"of the base loses the base's name. Here, a note with a trigger, a check or a forbidden word " +
			"stays in force as one line pointing at the base's rule; any other is retired with its address. " +
			"--as plat:N-0236 points at a note the base already has, one note per command. --force creates a note " +
			"despite a similar one or a near component. Only what reached the base's server counts, so running the " +
			"command again finishes what was left. --dry-run prints the table and writes nothing; an agent may run it, " +
			"and everything else is a person's act. Without a terminal and without --yes nothing is written.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNotePromote(cmd, *dir, args, o)
		},
	}
	cmd.Flags().StringVar(&o.to, "to", "", "name of the linked base (required)")
	cmd.Flags().StringVar(&o.as, "as", "", "the note of the base that already says it (plat:N-0236), with one note only")
	cmd.Flags().BoolVar(&o.force, "force", false, "create the note despite a similar one or a near component in the base")
	cmd.Flags().BoolVar(&o.yes, "yes", false, "do not ask: the table was read")
	cmd.Flags().BoolVar(&o.dryRun, "dry-run", false, "print the table and write nothing")
	return cmd
}

func runNotePromote(cmd *cobra.Command, dir string, ids []string, o promoteOpts) error {
	if o.to == "" {
		return missingInput("--to is required: name the linked base ('cerne backend bases' lists them)")
	}
	if o.as != "" && len(ids) > 1 {
		return fmt.Errorf("%w: --as points one note at one note of the base: run one command per note", app.ErrPromoteAs)
	}
	if !o.dryRun {
		if err := app.CheckOwnerAct("promoting a note to a linked base"); err != nil {
			all := strings.Join(ids, " ")
			return fmt.Errorf("%w. What an agent does: mark it (cerne note candidate %s --for %s, one id at a time), run cerne note promote %s --to %s --dry-run and show the table to the person", err, ids[0], o.to, all, o.to)
		}
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notes := make([]app.PromoteNote, len(ids))
	for i, id := range ids {
		notes[i] = app.PromoteNote{ID: id, As: o.as, Force: o.force}
	}
	table, err := app.PromoteRows(ctx.repoDir, ctx.projDir, notes, o.to)
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	printPromoteTable(w, table)
	if o.dryRun {
		fmt.Fprintln(w, "Nothing was written (--dry-run).")
		return nil
	}
	if !o.yes {
		if !promotable(table) {
			return errors.New("nothing to promote: see the reasons above")
		}
		if ok, err := confirmPromote(cmd); !ok {
			return err
		}
	}
	results, err := app.Promote(ctx.repoDir, ctx.projDir, table)
	if err != nil {
		return err
	}
	return printPromoted(w, results, o.to)
}

// confirmPromote asks the person who read the table.
func confirmPromote(cmd *cobra.Command) (bool, error) {
	in, w := cmd.InOrStdin(), cmd.OutOrStdout()
	if !promoteInteractive(in) {
		return false, errors.New("nothing was written: without a terminal to ask, read the table and run again with --yes")
	}
	fmt.Fprint(w, "Proceed? [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		fmt.Fprintln(w, "Cancelled. Nothing was written.")
		return false, nil
	}
	return true, nil
}

// printPromoted prints what was done with each note; a note not promoted is an
// error of the command.
func printPromoted(w io.Writer, results []app.PromoteResult, to string) error {
	var failed []error
	for _, r := range results {
		if r.Err != nil {
			fmt.Fprintf(w, "%s: not promoted: %v\n", r.ID, r.Err)
			failed = append(failed, r.Err)
			continue
		}
		fmt.Fprintln(w, r.Line(to))
	}
	if len(failed) > 0 {
		return fmt.Errorf("%d of %d notes not promoted: %w", len(failed), len(results), failed[0])
	}
	return nil
}

// promotable reports whether a row of the table has anything to do.
func promotable(t app.PromoteTable) bool {
	return slices.ContainsFunc(t.Rows, func(r app.PromoteRow) bool { return r.Action == app.PromoteDone || !r.Blocked() })
}

// printPromoteTable prints the table; the Notes screen says each state in the
// same words.
func printPromoteTable(w io.Writer, t app.PromoteTable) {
	fmt.Fprintf(w, "Promote to %s:\n", t.Base)
	if t.Notice != "" {
		fmt.Fprintln(w, t.Notice)
	}
	for _, r := range t.Rows {
		fmt.Fprintf(w, "\n%s  %s\n", r.ID, r.Title)
		// A refused row says why, then what helps to choose: nothing of what
		// would happen to it.
		refused := r.Blocked()
		if refused {
			printRefusals(w, r)
		} else {
			printPromoteAction(w, t.Base, r)
		}
		if r.Title != "" && r.Action != app.PromoteDone {
			printPromoteFacts(w, r, refused)
		}
		if !refused {
			printRefusals(w, r)
		}
	}
}

// printPromoteAction prints what is done in the base with row r.
func printPromoteAction(w io.Writer, base string, r app.PromoteRow) {
	target := ""
	if r.Target != nil {
		target = strings.TrimSpace(r.Target.ID + "  " + r.Target.Title)
	}
	switch r.Action {
	case app.PromoteCreate:
		fmt.Fprintf(w, "  in %s: create a new note\n", base)
	case app.PromotePoint:
		fmt.Fprintf(w, "  in %s: point at %s\n", base, target)
	case app.PromoteFinish:
		fmt.Fprintf(w, "  in %s: already created as %s; only the end here is left\n", base, target)
	case app.PromoteDone:
		fmt.Fprintf(w, "  already promoted as %s: nothing to do\n", r.Target.ID)
	}
}

// printPromoteFacts prints the closest note of the base, what happens to the
// note here and what a reader of the base will not have.
func printPromoteFacts(w io.Writer, r app.PromoteRow, refused bool) {
	switch {
	case r.Action != app.PromoteCreate: // the person or an earlier run chose
	case len(r.Similar) > 0:
		fmt.Fprintf(w, "  closest there: %s  %s\n", r.Similar[0].ID, r.Similar[0].Title)
	case r.ByWords != nil:
		fmt.Fprintf(w, "  closest there: %s  %s (by its words)\n", r.ByWords.ID, r.ByWords.Title)
	case r.NoIndex:
		fmt.Fprintln(w, "  closest there: not looked for, the base has no index to ask")
	case !refused:
		fmt.Fprintln(w, "  closest there: none found")
	}
	if !refused {
		if len(r.Keeps) > 0 {
			fmt.Fprintf(w, "  here: stays in force as one line pointing there (it has %s)\n", strings.Join(r.Keeps, ", "))
		} else {
			fmt.Fprintln(w, "  here: retired, with the address of the base's note")
		}
		if len(r.NotSent) > 0 {
			fmt.Fprintf(w, "  does not go: %s\n", strings.Join(r.NotSent, " · "))
		}
	}
	if len(r.OriginIDs) > 0 {
		fmt.Fprintf(w, "  ids that are not the base's, written as: origin:%s\n", strings.Join(r.OriginIDs, " · origin:"))
	}
	if len(r.OnlyHere) > 0 {
		fmt.Fprintf(w, "  only in this project: %s\n", strings.Join(r.OnlyHere, " · "))
	}
}

// printRefusals prints the reasons against row r, passed by --force or not.
func printRefusals(w io.Writer, r app.PromoteRow) {
	for _, p := range r.Refusals {
		switch {
		case !p.Force:
			fmt.Fprintf(w, "  refused: %s\n", p.Text)
		case r.Force:
			fmt.Fprintf(w, "  passed by --force: %s\n", p.Text)
		default:
			fmt.Fprintf(w, "  refused: %s (--force passes it)\n", p.Text)
		}
	}
}
