package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

func newNoteQuestionsCmd(dir *string) *cobra.Command {
	var clear bool
	var file string
	cmd := &cobra.Command{
		Use:   "questions [<id> <question>...]",
		Short: "Set the questions an active note answers, for the search (--clear removes them)",
		Long: "Replaces the whole list of questions of an active note (F-0742): at most 5, one line of at most 160 runes " +
			"each, in any language, in the words of who does not know the note yet. 'cerne search' finds the note by " +
			"them; the title, body and id do not change. --clear empties the list. " +
			"--file <table> writes many notes in one commit: one 'N-NNNN<TAB>question' per line ('#' starts a comment), " +
			"the list of each note named replaced by its lines. The whole table is checked before anything is written, " +
			"and running it again changes nothing.",
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case file != "" && (len(args) > 0 || clear):
				return fmt.Errorf("--file names the notes itself: pass no id, question or --clear with it")
			case file != "":
				return runNoteQuestionsFile(cmd, *dir, file)
			case len(args) == 0:
				return fmt.Errorf("provide the note id and its questions, or --file")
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
			if _, err := app.SetNoteQuestions(ctx.repoDir, ctx.projDir, map[string][]string{id: args[1:]}); err != nil {
				return err
			}
			n, err := store.LoadNote(ctx.repoDir, id)
			if err != nil {
				return err
			}
			if len(n.Questions) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s has no questions.\n", n.ID)
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s questions:\n  %s\n", n.ID, strings.Join(n.Questions, "\n  "))
			return nil
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "remove every question")
	cmd.Flags().StringVar(&file, "file", "", "table of 'N-NNNN<TAB>question' lines, written in one commit")
	return cmd
}

func runNoteQuestionsFile(cmd *cobra.Command, dir, file string) error {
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
			return fmt.Errorf("%s: line %d has no tab between the note id and the question", file, i+1)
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
	changed, err := app.SetNoteQuestions(ctx.repoDir, ctx.projDir, byID)
	if err != nil {
		return err
	}
	switch len(changed) {
	case 0:
		fmt.Fprintln(cmd.OutOrStdout(), "Every note already has these questions.")
	case 1:
		fmt.Fprintln(cmd.OutOrStdout(), "✓ 1 note updated — already synced.")
	default:
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %d notes updated — already synced.\n", len(changed))
	}
	return nil
}

// printQuestions lists a note's questions, one per line: a question may hold a
// comma.
func printQuestions(w io.Writer, questions []string) {
	for _, q := range questions {
		fmt.Fprintf(w, "question: %s\n", q)
	}
}

// printLeftQuestions names the questions of the old notes the successor had no
// room for.
func printLeftQuestions(w io.Writer, repoDir string, olds []string, succ store.Note) {
	var left []string
	for _, id := range olds {
		old, err := store.LoadNote(repoDir, id)
		if err != nil {
			continue
		}
		for _, q := range old.Questions {
			has := func(o string) bool { return strings.EqualFold(o, q) }
			if !slices.ContainsFunc(succ.Questions, has) && !slices.ContainsFunc(left, has) {
				left = append(left, q)
			}
		}
	}
	if len(left) > 0 {
		fmt.Fprintf(w, "  %s questions that did not fit (5 at most): %s\n", succ.ID, strings.Join(left, " | "))
	}
}
