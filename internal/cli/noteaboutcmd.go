package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// newNoteAboutCmd is the whole subject at once (F-0816): the list, and with
// --apply the about: condition on it.
func newNoteAboutCmd(dir *string) *cobra.Command {
	var apply bool
	var except, onBehalf string
	cmd := &cobra.Command{
		Use:   "about <word>[,<synonym>…]",
		Short: "List the notes that speak of a subject, and restrict them to the cards that deal with it (--apply)",
		Long: "Lists the active notes with one of the words in their title, gist or components and no about: condition yet, " +
			"each with how many cards it helped and was noise in, and changes nothing. A note with about: still needs " +
			"what brings it (a link, a file, a command, a component): it only shows when the card, or the file, command " +
			"or prompt at hand, has one of the words. --apply puts that condition on every note listed at that moment, " +
			"less --except, in one commit. It is the person's call: an agent is refused without --on-behalf \"<their words>\", " +
			"kept on each note's event. Always, subject and glossary notes, and notes that helped a card off the subject, " +
			"are listed apart and never changed.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !apply && (except != "" || onBehalf != "") {
				return fmt.Errorf("--except and --on-behalf go with --apply")
			}
			return runNoteAbout(cmd, *dir, args[0], splitInforms(except), onBehalf, apply)
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "put about: on every note listed")
	cmd.Flags().StringVar(&except, "except", "", "comma-separated N- ids --apply leaves alone")
	cmd.Flags().StringVar(&onBehalf, "on-behalf", "", "the person's words asking for --apply (an agent needs them)")
	return cmd
}

func runNoteAbout(cmd *cobra.Command, dir, list string, except []string, onBehalf string, apply bool) error {
	norm, err := domain.NormalizeNoteTriggers([]string{"about:" + list})
	if err != nil {
		return err
	}
	words := domain.AboutWords(norm)
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	take, left, err := app.NotesOfSubject(ctx.repoDir, words)
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	if apply {
		changed, err := app.ApplySubject(ctx.repoDir, ctx.projDir, words, except, onBehalf)
		if err != nil {
			return err
		}
		printNoteWhen(w, ctx.repoDir, changed)
		if len(changed) == 0 {
			fmt.Fprintln(w, "No note changed.")
		}
	} else {
		for _, n := range take {
			fmt.Fprintf(w, "%s  %s  · helped %d, noise %d\n", n.ID, n.Title, n.Helped, n.Noise)
		}
		if len(take) == 0 {
			fmt.Fprintf(w, "No note takes about:%s.\n", strings.Join(words, ","))
		}
	}
	if len(left) > 0 {
		fmt.Fprintln(w, "Left out:")
		for _, n := range left {
			fmt.Fprintf(w, "  %s  %s  · helped %d, noise %d — %s\n", n.ID, n.Title, n.Helped, n.Noise, n.Out)
		}
	}
	if !apply && len(take) > 0 {
		fmt.Fprintf(w, "The person decides; then: cerne note about %s --apply [--except N-x,N-y] (an agent adds --on-behalf \"<their words>\")\n", strings.Join(words, ","))
	}
	return nil
}

// printNoteWhen says the conditions each of the notes has now.
func printNoteWhen(w io.Writer, repoDir string, ids []string) {
	for _, id := range ids {
		if n, err := store.LoadNote(repoDir, id); err == nil {
			fmt.Fprintf(w, "%s when: %s\n", n.ID, strings.Join(n.When, ", "))
		}
	}
}
