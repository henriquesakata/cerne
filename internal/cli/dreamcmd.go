package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/store"
)

func newDreamCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "dream",
		Short: "Look across the project's recent sessions for what repeats and propose changes to the notes",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newDreamPendingCmd(&dir), newDreamAcceptCmd(&dir), newDreamRejectCmd(&dir))
	return cmd
}

func newDreamPendingCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "pending",
		Short: "List the open dream proposals with their count",
		Long: "Lists the open proposals of the project's queue and of this machine's personal one: number, kind, target, in how many sessions " +
			"the pattern showed up, and the start of the text. A personal proposal is marked: it lives only in this project's local cache. --json for structured output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			open, err := app.DreamPending(ctx.repoDir, filepath.Dir(ctx.repoDir))
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if open == nil {
					open = []store.DreamProposal{}
				}
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(open)
			}
			if len(open) == 0 {
				fmt.Fprintln(out, "No open dream proposals.")
				return nil
			}
			for _, p := range open {
				scope := ""
				if p.Scope == "personal" {
					scope = "  personal (this machine only)"
				}
				target := ""
				if p.Target != "" {
					target = "  " + p.Target
				}
				fmt.Fprintf(out, "#%d  %s%s%s  %d sessions  %s\n", p.N, p.Kind, target, scope, p.Count, dreamStart(p.Text))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the proposals as JSON")
	return cmd
}

// dreamStart is the first 80 characters of a text on one line.
func dreamStart(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return string(r)
}

// dreamNumber reads a proposal number, with or without the leading #.
func dreamNumber(arg string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
	if err != nil {
		return 0, fmt.Errorf("%q is not a proposal number (see 'cerne dream pending')", arg)
	}
	return n, nil
}

func newDreamAcceptCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "accept <n>",
		Short: "Accept a dream proposal: apply it by the operation of its kind (a person decides)",
		Long: "Applies proposal <n> by the operation that already exists for its kind: a new note, an erratum, a replacement, a merge or a retirement. " +
			"The note it makes or changes records the proposal and the sessions it came from. A personal proposal creates nothing: " +
			"it prints the text to keep in your agent's memory and the folder of that memory. An out-of-date instruction proposal replaces " +
			"only the quoted line of the instruction file in the working tree, prints the diff and commits nothing; it refuses when the line is gone. " +
			"Only a person runs it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := dreamNumber(args[0])
			if err != nil {
				return err
			}
			if err := app.CheckHumanDreamDecision(); err != nil {
				return err
			}
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			instr, err := harness.ProjectInstructionFiles(ctx.projDir)
			if err != nil {
				return err
			}
			got, err := app.AcceptDream(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), instr, n)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			p := got.Proposal
			switch {
			case p.Scope == "personal":
				fmt.Fprintf(out, "#%d accepted (personal): no note was created and nothing was written to the backend.\n", p.N)
				fmt.Fprintf(out, "Text for your agent's memory:\n\n%s\n\n", p.Text)
				if got.MemoryDir != "" {
					fmt.Fprintf(out, "Memory folder: %s\n", got.MemoryDir)
				} else {
					fmt.Fprintln(out, "No Claude Code memory folder was found for this project; keep the text in your agent's own memory.")
				}
			case p.Kind == "instruction":
				fmt.Fprintf(out, "#%d accepted: the line was replaced in %s; nothing was committed. Review the change and commit it yourself.\n\n%s", p.N, p.Target, got.Diff)
			default:
				fmt.Fprintf(out, "#%d accepted: %s %s\n", p.N, dreamVerb(p.Kind), got.ID)
			}
			return nil
		},
	}
}

// dreamVerb is what an accepted proposal of that kind did to the note.
func dreamVerb(kind string) string {
	switch kind {
	case "new":
		return "created"
	case "errata":
		return "added an erratum to"
	case "supersede":
		return "replaced by"
	case "merge":
		return "merged into"
	}
	return "retired"
}

func newDreamRejectCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "reject <n>",
		Short: "Reject a dream proposal: it closes and nothing changes (a person decides)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := dreamNumber(args[0])
			if err != nil {
				return err
			}
			if err := app.CheckHumanDreamDecision(); err != nil {
				return err
			}
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			p, err := app.RejectDream(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), n, reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "#%d rejected: nothing was changed.\n", p.N)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why it is rejected")
	return cmd
}
