package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// approvalNowStale is the line a write that left an approved spec stale
// prints (F-0318), push and clarify alike (F-0556): feature id, twice.
const approvalNowStale = "%s: approval is now stale — spec changed since approval; it is approved again with 'cerne feature approve %s' (start is blocked until then)\n"

// printApproval says where an answer or a correction left the approval of an
// approved feature's spec (F-0556); nothing for any other answer.
func printApproval(w io.Writer, ans app.Answered) {
	switch ans.Approval {
	case app.ApprovalKept:
		fmt.Fprintf(w, "%s: approval still valid — the spec still matches what was approved\n", ans.Entity)
	case app.ApprovalStale:
		fmt.Fprintf(w, approvalNowStale, ans.Entity, ans.Entity)
	}
}

func newClarifyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clarify",
		Short: "List and answer open [ESCLARECER]/[CLARIFY] markers from the terminal",
	}
	cmd.AddCommand(verbs.MarkChat(newClarifyListCmd()))
	cmd.AddCommand(verbs.MarkLocal(newClarifyAnswerCmd()))
	cmd.AddCommand(verbs.MarkLocal(newClarifyCorrectCmd()))
	return cmd
}

func newClarifyListCmd() *cobra.Command {
	var dir string
	var asJSON, resolved bool
	cmd := &cobra.Command{
		Use:   "list [<id>]",
		Short: "List open clarifications across live entities (or one entity)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(dir)
			if err != nil {
				return err
			}
			id := ""
			if len(args) == 1 {
				id = args[0]
			}
			list := app.ListClarifications
			if resolved {
				// --resolved swaps the queue: the answered markers are the ones
				// a correction can target (F-0197).
				list = app.ListResolvedClarifications
			}
			items, err := list(ctx.repoDir, id)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if items == nil {
					items = []app.OpenClarification{}
				}
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(items)
			}
			if len(items) == 0 {
				if resolved {
					fmt.Fprintln(out, "no answered clarifications")
				} else {
					fmt.Fprintln(out, "no open clarifications")
				}
				return nil
			}
			lastDoc := ""
			for _, c := range items {
				if c.Doc != lastDoc {
					fmt.Fprintf(out, "%s — %s\n", c.Entity, c.Doc)
					lastDoc = c.Doc
				}
				q := c.Question
				if q == "" {
					q = "(no question)"
				}
				fmt.Fprintf(out, "  #%d  %s\n", c.Index, q)
				if len(c.Options) > 0 {
					opts := make([]string, len(c.Options))
					for k, o := range c.Options {
						opts[k] = fmt.Sprintf("%d: %s", k+1, o)
					}
					if c.Recommended > 0 {
						opts[c.Recommended-1] += " (recommended)"
					}
					fmt.Fprintf(out, "      options: %s\n", strings.Join(opts, ", "))
				}
			}
			if resolved {
				fmt.Fprintf(out, "\ncorrect one with: cerne clarify correct <id> <n> --answer \"...\"\n")
			} else {
				fmt.Fprintf(out, "\nanswer one with: cerne clarify answer <id> <n> --answer \"...\" (or --pick <k>)\n")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable output")
	cmd.Flags().BoolVar(&resolved, "resolved", false, "list the ANSWERED clarifications instead (the correction queue)")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

// errPlaceholderAnswer refuses an answer that is still a command template's
// slot (F-0330): the approve refusal prints --answer "...", and run as typed it
// would record "..." as the human's answer.
var errPlaceholderAnswer = errors.New("the answer is still a placeholder")

// placeholderAnswer reports an answer that is still a slot: what
// doccheck.Unwritten reads as template (blank, <…> slots, quoted or
// emphasized ones), or the bare ellipsis the refusal prints, which Unwritten
// keeps as written text.
func placeholderAnswer(a string) bool {
	t := strings.TrimSpace(a)
	return doccheck.Unwritten(a) || t == "..." || t == "…"
}

func newClarifyAnswerCmd() *cobra.Command {
	var dir, answer, expect string
	var pick int
	cmd := &cobra.Command{
		Use:   "answer <id> <n>",
		Short: "Answer the n-th open clarification of an entity",
		Long: "Rewrites the n-th open [ESCLARECER]/[CLARIFY] marker of the entity to its\n" +
			"resolved form ([ESCLARECIDO: question → answer]) and pushes through the\n" +
			"standard pipeline. Use --answer for free text or --pick to choose one of the\n" +
			"marker's proposed options (see 'cerne clarify list'). --expect <key> (printed\n" +
			"by the approve refusal) refuses, writing nothing, when the n-th open marker\n" +
			"is no longer the one the command was printed for.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 1 {
				return fmt.Errorf("invalid clarification index %q: expected a 1-based number from 'cerne clarify list %s'", args[1], id)
			}
			if answer != "" && pick > 0 {
				return errors.New("--answer and --pick are mutually exclusive")
			}
			if answer == "" && pick <= 0 {
				return errors.New("provide the answer with --answer \"...\" or --pick <k>")
			}
			if pick <= 0 && placeholderAnswer(answer) {
				return fmt.Errorf("%w: %q — replace it with the actual answer (or choose an option with --pick <k>)", errPlaceholderAnswer, answer)
			}
			ctx, err := resolveProject(dir)
			if err != nil {
				return err
			}
			if pick > 0 {
				items, err := app.ListClarifications(ctx.repoDir, id)
				if err != nil {
					return err
				}
				var target *app.OpenClarification
				for i := range items {
					if items[i].Index == n {
						target = &items[i]
						break
					}
				}
				if target == nil {
					return fmt.Errorf("%w: %s has no open clarification #%d", app.ErrClarificationGone, id, n)
				}
				// The guard first: a moved number's options belong to another marker.
				if err := app.ExpectedClarification(id, n, *target, expect); err != nil {
					return err
				}
				if len(target.Options) == 0 {
					return fmt.Errorf("clarification #%d has no proposed options — use --answer", n)
				}
				if pick > len(target.Options) {
					return fmt.Errorf("--pick %d out of range: clarification #%d has %d option(s)", pick, n, len(target.Options))
				}
				answer = target.Options[pick-1]
			}
			ans, err := app.AnswerClarification(ctx.repoDir, ctx.projDir, id, n, expect, answer)
			if err != nil {
				if errors.Is(err, app.ErrClarificationGone) {
					return fmt.Errorf("%w — the document may have advanced; re-run 'cerne clarify list %s'", err, id)
				}
				return err
			}
			q := ans.Question
			if q == "" {
				q = "(no question)"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "answered %s #%d: %s → %s\n", ans.Entity, n, q, ans.Answer)
			printApproval(cmd.OutOrStdout(), ans)
			return nil
		},
	}
	cmd.Flags().StringVar(&answer, "answer", "", "free-text answer to the question")
	cmd.Flags().IntVar(&pick, "pick", 0, "choose the k-th proposed option, in the order 'clarify list' shows")
	cmd.Flags().StringVar(&expect, "expect", "", "refuse unless the n-th open marker is still the one this key names (printed by the approve refusal)")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}

// newClarifyCorrectCmd exposes the correction path (F-0197): the answer was
// registered, but it was wrong or incomplete. The previous answer is kept in
// the marker's trail — correcting adds, it does not erase.
func newClarifyCorrectCmd() *cobra.Command {
	var dir, answer string
	cmd := &cobra.Command{
		Use:   "correct <id> <n>",
		Short: "Correct or complete the n-th ANSWERED clarification of an entity",
		Long: "Appends a new answer to the trail of the n-th answered marker of the entity\n" +
			"([ESCLARECIDO: question → previous → new]) and pushes through the standard\n" +
			"pipeline. The index comes from 'cerne clarify list --resolved'. The previous\n" +
			"answer is kept: the document carries what was corrected next to the correction.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 1 {
				return fmt.Errorf("invalid clarification index %q: expected a 1-based number from 'cerne clarify list --resolved %s'", args[1], id)
			}
			if strings.TrimSpace(answer) == "" {
				return errors.New("provide the corrected answer with --answer \"...\"")
			}
			ctx, err := resolveProject(dir)
			if err != nil {
				return err
			}
			ans, err := app.CorrectClarification(ctx.repoDir, ctx.projDir, id, n, answer)
			if err != nil {
				if errors.Is(err, app.ErrClarificationGone) {
					return fmt.Errorf("%w — the document may have advanced; re-run 'cerne clarify list --resolved %s'", err, id)
				}
				return err
			}
			q := ans.Question
			if q == "" {
				q = "(no question)"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s — %s\ncorrected: %s → %s\n", ans.Entity, ans.Doc, q, ans.Answer)
			printApproval(cmd.OutOrStdout(), ans)
			return nil
		},
	}
	cmd.Flags().StringVar(&answer, "answer", "", "the corrected answer")
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	return cmd
}
