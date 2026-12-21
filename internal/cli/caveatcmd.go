package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// Caveats (CV-, F-0699): a temporary warning to every agent of the project,
// with a mandatory review date, closed by hand.

func newCaveatCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "caveat",
		Short: "Temporary warnings (CV-) every agent gets at session start and before a matching command or edit",
		Long: "A caveat is a project-wide warning that holds for a known time, e.g. \"do not run X from main until MR Y merges\" " +
			"while production is ahead of main. Every agent of the project gets its gist at session start (the board and " +
			"CONTEXT.md) and, when it declares --when triggers, before a matching shell command or edit (the note blocks of " +
			"F-0457). It never blocks a command (that is 'cerne guard'). It needs a review date (--until, at most " +
			fmt.Sprint(domain.MaxCaveatDays) + " days away) and is closed by hand: 'done' when the condition ended, 'drop' when it " +
			"was a mistake, 'extend' with a reason when it still holds. Past the date it shows as OVERDUE until someone decides. " +
			"Knowledge that holds longer is a note ('cerne note new').",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkChat(newCaveatNewCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newCaveatListCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newCaveatShowCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newCaveatDoneCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newCaveatDropCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newCaveatExtendCmd(&dir)))
	return cmd
}

func newCaveatNewCmd(dir *string) *cobra.Command {
	var gist, until, file, informs, facet, component string
	var when []string
	var force bool
	cmd := &cobra.Command{
		Use:   "new <title>",
		Short: "Register an active caveat: --gist and --until required, --when to show it before a matching command or edit",
		Long: "Registers a caveat (active). --gist is the one line (at most 160 runes) every agent reads: what to do or avoid. " +
			"--until is the review date (YYYY-MM-DD, today up to " + fmt.Sprint(domain.MaxCaveatDays) + " days away). " +
			"--when (repeatable) shows it right before a matching tool call: bash:<words> (e.g. bash:sync-realm) or " +
			"edit:<path>|edit:<dir>/**. The optional body comes from --file or piped stdin. An active caveat with a similar " +
			"title refuses the creation; --force overrides it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body, err := readOptionalBody(cmd, file)
			if err != nil {
				return err
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			notice := componentNotice(cmd, ctx.repoDir, component)
			c, err := app.CreateCaveat(ctx.repoDir, ctx.projDir, app.CaveatInput{
				Title: args[0], Gist: gist, Body: body, Until: until, When: when,
				Informs: splitInforms(informs), Facets: splitInforms(facet), Components: splitInforms(component), Force: force,
			}, time.Now())
			if err != nil {
				return err
			}
			notice()
			fmt.Fprintf(cmd.OutOrStdout(), "%s created (active) until %s — %s\n", c.ID, c.Until, c.Title)
			return nil
		},
	}
	cmd.Flags().StringVar(&gist, "gist", "", "the one line (at most 160 runes) every agent reads: what to do or avoid (required)")
	cmd.Flags().StringVar(&until, "until", "", fmt.Sprintf("review date, YYYY-MM-DD, at most %d days from today (required)", domain.MaxCaveatDays))
	cmd.Flags().StringArrayVar(&when, "when", nil, "trigger that shows the caveat before a tool call (repeatable): bash:<words> or edit:<path>|edit:<dir>/**")
	cmd.Flags().StringVar(&file, "file", "", "file with the caveat's context (defaults to piped stdin)")
	cmd.Flags().StringVar(&informs, "informs", "", "comma-separated F-/E-/T-/B-/D-/RB-/N-/I- ids this caveat informs")
	cmd.Flags().StringVar(&facet, "facet", "", "facets (CSV; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (CSV)")
	cmd.Flags().BoolVar(&force, "force", false, "bypass the duplicate guard for a consciously distinct caveat, and accept a component near an existing one")
	return cmd
}

func newCaveatListCmd(dir *string) *cobra.Command {
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the active caveats (--all adds the closed ones): id, review date, title",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			cs, err := app.ListCaveats(ctx.repoDir, all)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(struct {
					Caveats []store.Caveat `json:"caveats"`
				}{cs})
			}
			now := time.Now()
			for _, c := range cs {
				fmt.Fprintln(w, caveatListLine(c, now, all))
			}
			if len(cs) == 0 && all {
				fmt.Fprintln(w, "No caveats.")
			} else if len(cs) == 0 {
				fmt.Fprintln(w, "No active caveats.")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include resolved and dropped caveats (each line says its state)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

// caveatListLine is "CV-NNNN  until <date>  <title>", OVERDUE past the date
// of an active one; withState puts the state first.
func caveatListLine(c store.Caveat, now time.Time, withState bool) string {
	date := "until " + c.Until
	if c.State == domain.CaveatActive && domain.CaveatOverdue(c.Until, now) {
		date = "OVERDUE since " + c.Until
	}
	parts := []string{c.ID}
	if withState {
		parts = append(parts, string(c.State))
	}
	return strings.Join(append(parts, date, c.Title), "  ")
}

func newCaveatShowCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <id>",
		Short: "Show one caveat (same as 'cerne show CV-NNNN')",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !strings.HasPrefix(strings.ToUpper(args[0]), "CV-") {
				return fmt.Errorf("%q is not a caveat id (CV-NNNN): use 'cerne show'", args[0])
			}
			return runShow(cmd, *dir, args[0], "", asJSON, false)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func newCaveatDoneCmd(dir *string) *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "done <id>",
		Short: "Close a caveat whose condition ended (active -> resolved)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			c, err := app.ResolveCaveat(ctx.repoDir, ctx.projDir, args[0], note)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n", c.ID, domain.CaveatActive, c.State)
			return nil
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "what ended the condition (optional)")
	return cmd
}

func newCaveatDropCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "drop <id>",
		Short: "Discard a caveat registered by mistake (active -> dropped, --reason required)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			c, err := app.DropCaveat(ctx.repoDir, ctx.projDir, args[0], reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n", c.ID, domain.CaveatActive, c.State)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why it is discarded (required)")
	return cmd
}

func newCaveatExtendCmd(dir *string) *cobra.Command {
	var until, reason string
	cmd := &cobra.Command{
		Use:   "extend <id>",
		Short: fmt.Sprintf("Move a caveat's review date (--until within %d days of today and --reason required)", domain.MaxCaveatDays),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			c, err := app.ExtendCaveat(ctx.repoDir, ctx.projDir, args[0], until, reason, time.Now())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s: until %s (%s)\n", c.ID, c.Until, reason)
			return nil
		},
	}
	cmd.Flags().StringVar(&until, "until", "", "the new review date, YYYY-MM-DD (required)")
	cmd.Flags().StringVar(&reason, "reason", "", "why the caveat still holds (required)")
	return cmd
}
