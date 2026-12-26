package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// newQuestionsCmd is the questions command of a note, a decision or a runbook
// (F-0742, F-0750): prefix is the one of its ids.
func newQuestionsCmd(dir *string, kind, prefix string) *cobra.Command {
	var clear bool
	var file string
	cmd := &cobra.Command{
		Use:   "questions [<id> <question>...]",
		Short: "Set the questions an active " + kind + " answers, for the search (--clear removes them)",
		Long: "Replaces the whole list of questions of an active " + kind + ": at most 5, one line of at most 160 runes " +
			"each, in any language, in the words of who does not know the " + kind + " yet. 'cerne search' finds the " + kind + " by " +
			"them; the title, body and id do not change. --clear empties the list. " +
			"--file <table> writes many entries in one commit: one 'id<TAB>question' per line ('#' starts a comment), " +
			"the id of a note (N-), a decision (D-) or a runbook (RB-), the list of each one named replaced by its lines. " +
			"The whole table is checked before anything is written, and running it again changes nothing.",
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case file != "" && (len(args) > 0 || clear):
				return fmt.Errorf("--file names the ids itself: pass no id, question or --clear with it")
			case file != "":
				return runQuestionsFile(cmd, *dir, file)
			case len(args) == 0:
				return fmt.Errorf("provide the %s id and its questions, or --file", kind)
			case !strings.HasPrefix(args[0], prefix+"-"):
				return fmt.Errorf("%s is not the id of a %s (%s-NNNN)", args[0], kind, prefix)
			case clear && len(args) > 1:
				return fmt.Errorf("pass questions or --clear, not both")
			case !clear && len(args) == 1:
				return fmt.Errorf("provide at least one question, or --clear")
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			id := args[0]
			if _, err := app.SetQuestions(ctx.repoDir, ctx.projDir, map[string][]string{id: args[1:]}); err != nil {
				return err
			}
			questions, err := questionsOf(ctx.repoDir, id)
			if err != nil {
				return err
			}
			if len(questions) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s has no questions.\n", id)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s questions:\n  %s\n", id, strings.Join(questions, "\n  "))
			return nil
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "remove every question")
	cmd.Flags().StringVar(&file, "file", "", "table of 'id<TAB>question' lines (N-, D- and RB- ids), written in one commit")
	return cmd
}

func runQuestionsFile(cmd *cobra.Command, dir, file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	byID := map[string][]string{}
	for i, line := range strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, q, ok := strings.Cut(line, "\t")
		if !ok {
			return fmt.Errorf("%s: line %d has no tab between the id and the question", file, i+1)
		}
		id = strings.TrimSpace(id)
		byID[id] = append(byID[id], q)
	}
	if len(byID) == 0 {
		return fmt.Errorf("%s has no line to write", file)
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	changed, err := app.SetQuestions(ctx.repoDir, ctx.projDir, byID)
	if err != nil {
		return err
	}
	switch len(changed) {
	case 0:
		fmt.Fprintln(cmd.OutOrStdout(), "Every one of them already has these questions.")
	case 1:
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s updated — already synced.\n", changed[0])
	default:
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %d %s updated — already synced.\n", len(changed), app.QuestionedNoun(changed))
	}
	return nil
}

// printQuestions lists the questions of an entity, one per line: a question may hold a
// comma.
func printQuestions(w io.Writer, questions []string) {
	for _, q := range questions {
		fmt.Fprintf(w, "question: %s\n", q)
	}
}

// questionsOf reads the questions of a note, a decision or a runbook.
func questionsOf(repoDir, id string) ([]string, error) {
	switch prefix, _, _ := strings.Cut(id, "-"); prefix {
	case "D":
		d, err := store.LoadDecision(repoDir, id)
		return d.Questions, err
	case "RB":
		rb, err := store.LoadRunbook(repoDir, id)
		return rb.Questions, err
	default:
		n, err := store.LoadNote(repoDir, id)
		return n.Questions, err
	}
}

// printLeftQuestions names the questions of the old ones the successor had no
// room for.
func printLeftQuestions(w io.Writer, repoDir string, olds []string, succ string) {
	kept, err := questionsOf(repoDir, succ)
	if err != nil || len(kept) < domain.QuestionsMax {
		return // it had room, or is not active and took none
	}
	var left []string
	for _, id := range olds {
		questions, err := questionsOf(repoDir, id)
		if err != nil {
			continue
		}
		for _, q := range questions {
			has := func(o string) bool { return strings.EqualFold(o, q) }
			if !slices.ContainsFunc(kept, has) && !slices.ContainsFunc(left, has) {
				left = append(left, q)
			}
		}
	}
	if len(left) > 0 {
		fmt.Fprintf(w, "  %s questions that did not fit (5 at most): %s\n", succ, strings.Join(left, " | "))
	}
}
