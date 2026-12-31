package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// newHandoffCmd is the baton-passing area (F-0368): a handoff recorded by
// `cerne work handoff` carries its own HO- code; the receiver takes it here.
func newHandoffCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "handoff",
		Short: "Take, list, cancel, link or amend the handoffs (HO-) works pass on",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newHandoffTakeCmd(&dir), newHandoffListCmd(&dir), newHandoffCancelCmd(&dir),
		newHandoffLinkCmd(&dir), newHandoffAmendCmd(&dir))
	return cmd
}

func newHandoffTakeCmd(dir *string) *cobra.Command {
	var title, note string
	cmd := &cobra.Command{
		Use:   "take <HO-id> [--title <description>] [--note <text>]",
		Short: "Take a pending handoff: open your own work, close the origin, read the brief",
		Long: "Takes a pending handoff in one commit: opens a new active work with the origin's title (or --title) and " +
			"refs, bound to this session (or subagent) by the bind hook, marks the handoff taken (by, when, which work, --note), and " +
			"closes the origin as done ('handed off to <new> via <HO>') — an origin no longer active is left as it is. " +
			"Then prints the brief and the next step. A handoff already taken, superseded or cancelled is refused, " +
			"saying why, and nothing is written.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			r, err := app.TakeHandoff(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), app.CurrentSession(), args[0], title, note)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s taken by %s at %s — %s created (active) — %s\n", r.Taken.ID, r.Taken.TakenBy, store.UTCMinute(*r.Taken.TakenAt), r.ID, r.Title)
			if r.Taken.TakenNote != "" { // F-0368 crit. 18: the receiver's read-back, echoed
				fmt.Fprintf(out, "read-back: %s\n", r.Taken.TakenNote)
			}
			switch {
			case r.OriginClosed:
				fmt.Fprintf(out, "closed %s (handed off to %s via %s)\n", r.From, r.ID, r.Taken.ID)
			case r.OriginMissing:
				fmt.Fprintf(out, "%s is no longer in the backend: nothing to close\n", r.Taken.FromWork)
			default:
				fmt.Fprintf(out, "%s is %s: left as it is\n", r.Taken.FromWork, r.OriginState)
			}
			if len(r.DroppedRefs) > 0 {
				fmt.Fprintf(out, "refs no longer in the backend, left off %s: %s\n", r.ID, strings.Join(r.DroppedRefs, ","))
			}
			if r.Warning != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", r.Warning)
			}
			// The brief carries the next step (and the contingencies) in its own sections: printed once.
			fmt.Fprintf(out, "brief of %s:\n%s\n", r.Taken.ID, r.Brief)
			if r.Taken.TakenNote == "" { // F-0368 crit. 18: a warning only; the take is done and is not repeated
				fmt.Fprintln(cmd.ErrOrStderr(), `warning: no read-back recorded — next time pass --note "<what you understood + first action>"`)
			}
			// The origin's entry is the brief just printed; the crossing refs' follow.
			for _, h := range r.Handoffs {
				if h.HO != r.Taken.ID {
					printHandoff(out, h)
				}
			}
			if t := taskRef(r.Refs); t != "" { // E-0005 criterion 9: the session binds here
				printTaskIndex(out, ctx.projDir, ctx.repoDir, t, r.ID, true, cardsAmong(r.Refs)...)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "description of the new work (defaults to the origin's)")
	cmd.Flags().StringVar(&note, "note", "", "what the receiver confirms or adds, recorded on the handoff")
	return cmd
}

// handoffNow is the clock of the relative ages ("pending 3h"); tests pin it.
var handoffNow = time.Now

// takenWindow is how far back the default list shows taken handoffs.
const takenWindow = 14 * 24 * time.Hour

func newHandoffListCmd(dir *string) *cobra.Command {
	var state string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list [--state pending|taken|superseded|cancelled|all] [--json]",
		Short: "List the handoffs: pending ones first, then those taken in the last 14 days",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if state != "" && state != "all" && !slices.Contains([]domain.HandoffState{domain.HandoffPending, domain.HandoffTaken, domain.HandoffSuperseded, domain.HandoffCancelled}, domain.HandoffState(state)) {
				return fmt.Errorf("--state %q: want pending, taken, superseded, cancelled or all", state)
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			all, err := app.ListHandoffs(ctx.repoDir)
			if err != nil {
				return err
			}
			now := handoffNow()
			list := []store.Handoff{}
			for _, h := range all {
				switch {
				case state == "" && h.State == domain.HandoffTaken && h.TakenAt != nil && now.Sub(*h.TakenAt) > takenWindow:
				case state == "" && h.State != domain.HandoffPending && h.State != domain.HandoffTaken:
				case state != "" && state != "all" && string(h.State) != state:
				default:
					list = append(list, h)
				}
			}
			out := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(list)
			}
			if len(list) == 0 {
				fmt.Fprintln(out, "no handoffs")
				return nil
			}
			titles, err := app.WorkTitles(ctx.repoDir)
			if err != nil {
				return err
			}
			for _, h := range list {
				fmt.Fprintln(out, h.Line(titles[h.FromWork], now))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "only this state: pending|taken|superseded|cancelled|all (default: pending + taken in the last 14 days)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output, every field")
	return cmd
}

func newHandoffCancelCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "cancel <HO-id> --reason <why>",
		Short: "Withdraw a pending handoff, with a reason",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			if err := app.CancelHandoff(ctx.repoDir, ctx.projDir, args[0], reason); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s cancelled: %s\n", strings.ToUpper(strings.TrimSpace(args[0])), reason)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the handoff is withdrawn (required)")
	return cmd
}

// printHandoff prints a work's last handoff (F-0339) and how to take it over:
// by its HO- code when it has one (F-0368), else with --from.
func printHandoff(out io.Writer, h app.WorkHandoff) {
	fmt.Fprintf(out, "last handoff of %s (%s, %s):\n%s\n", h.ID, h.Entry.Date, h.Entry.Author, h.Entry.Text)
	switch {
	case !h.Hint:
	case h.HO != "":
		fmt.Fprintf(out, "take it over: cerne handoff take %s\n", h.HO)
	default:
		fmt.Fprintf(out, "take it over: cerne work start \"<description>\" --from %s\n", h.ID)
	}
}

// printRefsChanged reports what a link changed: the work, the handoff that moved
// with it and the ids added (+) and removed (-).
func printRefsChanged(out io.Writer, r app.LinkResult) {
	if len(r.Added)+len(r.Removed) == 0 {
		fmt.Fprintln(out, "nothing to change: the refs already say so")
		return
	}
	who := r.Work
	if r.Handoff != "" {
		who = r.Handoff + " and " + r.Work
	}
	var d []string
	for _, id := range r.Added {
		d = append(d, "+"+id)
	}
	for _, id := range r.Removed {
		d = append(d, "-"+id)
	}
	fmt.Fprintf(out, "%s: refs %s\n", who, strings.Join(d, " "))
}

// linkFlags wires --ref and --unlink and returns the parsed lists after the
// command ran; a call with neither is refused.
func linkFlags(cmd *cobra.Command) (add, remove *string) {
	add, remove = new(string), new(string)
	cmd.Flags().StringVar(add, "ref", "", "comma-separated ids to add to the refs")
	cmd.Flags().StringVar(remove, "unlink", "", "comma-separated ids to take off the refs")
	return add, remove
}

func requireLinkFlags(add, remove string) error {
	if strings.TrimSpace(add) == "" && strings.TrimSpace(remove) == "" {
		return fmt.Errorf("nothing to link: pass --ref <ids> and/or --unlink <ids>")
	}
	return nil
}

func newHandoffLinkCmd(dir *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link <HO-id> [--ref <ids>] [--unlink <ids>]",
		Short: "Add or remove cards on a pending handoff and its origin work, keeping the HO- code",
		Long: "Changes the refs of a pending handoff and of the work it came from, in one commit (F-0678), so a card the " +
			"brief names but the refs forgot is covered without a new handoff: the board marks it as waiting for an agent. " +
			"--ref ids are validated like 'work start --ref'; an id in both lists is refused; a handoff already taken, " +
			"superseded or cancelled is refused. Nothing to change writes nothing.",
		Args: cobra.ExactArgs(1),
	}
	add, remove := linkFlags(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := requireLinkFlags(*add, *remove); err != nil {
			return err
		}
		ctx, err := resolveProject(*dir)
		if err != nil {
			return err
		}
		r, err := app.LinkHandoff(ctx.repoDir, ctx.projDir, args[0], splitInforms(*add), splitInforms(*remove))
		if err != nil {
			return err
		}
		printRefsChanged(cmd.OutOrStdout(), r)
		return nil
	}
	return cmd
}

func newHandoffAmendCmd(dir *string) *cobra.Command {
	var next, file string
	var ifs []string
	cmd := &cobra.Command{
		Use:   "amend <HO-id> [--next <step>] [--file <brief.md>] [--if \"<condition> → <action>\"]…",
		Short: "Change the next step, the brief or the contingencies of a pending handoff, keeping the HO- code",
		Long: "Replaces only the fields given on a pending handoff (F-0678), in one commit, with a handoff.amended event " +
			"naming them: --next the next step, --file the giver's brief (the evidence and the work log stay), --if the " +
			"contingencies (repeatable, replaces the list). With no flag it is refused. A handoff already taken, superseded " +
			"or cancelled is refused. The receiver's take opens the work with what the handoff says now.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var n, b *string
			if cmd.Flags().Changed("next") {
				n = &next
			}
			if cmd.Flags().Changed("file") {
				body, err := readOptionalBody(cmd, file)
				if err != nil {
					return err
				}
				b = &body
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			fields, err := app.AmendHandoff(ctx.repoDir, ctx.projDir, args[0], n, b, ifs)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s amended: %s\n", strings.ToUpper(strings.TrimSpace(args[0])), strings.Join(fields, ","))
			return nil
		},
	}
	cmd.Flags().StringVar(&next, "next", "", "the new next step")
	cmd.Flags().StringVar(&file, "file", "", "markdown file with the new brief")
	cmd.Flags().StringArrayVar(&ifs, "if", nil, `a contingency "<condition> → <action>"; the flags given replace the list (repeatable)`)
	return cmd
}
