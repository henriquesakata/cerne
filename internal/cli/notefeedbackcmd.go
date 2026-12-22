package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// newNoteFeedbackCmd is local: what a card was shown is in this machine's
// delivery log (F-0710).
func newNoteFeedbackCmd(dir *string) *cobra.Command {
	var helped, noise string
	cmd := &cobra.Command{
		Use:   "feedback <card-id>",
		Short: "Say which notes helped on a concluded card and which were noise",
		Long: "Records, for an implemented or done feature, bug or task, which of the notes shown to its sessions " +
			"helped (changed what you did) and which were noise (nothing to do with the task); leave out one that is " +
			"neither, or that you did not see. 'cerne feature complete' lists the notes. Only a note shown to the card " +
			"on this machine is accepted. A new answer replaces the card's earlier one whole, and 'cerne note show' " +
			"counts them per context.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			id := domain.CanonicalID(args[0])
			h, n := splitInforms(helped), splitInforms(noise)
			nh, nn, err := app.RecordNoteFeedback(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), id, h, n, time.Now())
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "✓ note feedback recorded on %s: %d helped, %d noise\n", id, nh, nn)
			return nil
		},
	}
	cmd.Flags().StringVar(&helped, "helped", "", "comma-separated N- ids that changed what you did")
	cmd.Flags().StringVar(&noise, "noise", "", "comma-separated N- ids that had nothing to do with the task")
	return cmd
}

// notesPromptMax is how many notes the question lists.
const notesPromptMax = 10

// printCompleteNotes is the read-only question after a complete (F-0710): the
// active notes shown to the card's sessions. It writes nothing, not even a
// delivery (the card is closed, so it would count on the session's next one),
// and is silent without notes, for an epic and on any failure.
func printCompleteNotes(w io.Writer, repoDir, id string) {
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil || lint.IsEpic(id, all) {
		return
	}
	shown, err := app.ShownNotes(filepath.Dir(repoDir), repoDir, id)
	shown = slices.DeleteFunc(shown, func(n app.ShownNote) bool { return !n.Active })
	if err != nil || len(shown) == 0 {
		return
	}
	fmt.Fprintf(w, "Which of these notes helped on %s, and which were noise?\n", id)
	for i, n := range shown {
		if i == notesPromptMax {
			fmt.Fprintf(w, "  and %d more\n", len(shown)-i)
			break
		}
		how := "read"
		if !n.Read {
			how = fmt.Sprintf("shown %d times, not read", n.Shown)
			if n.Shown == 1 {
				how = "shown 1 time, not read"
			}
		}
		fmt.Fprintf(w, "  %s  %s  (%s)\n", n.ID, n.Title, how)
	}
	fmt.Fprintln(w, "helped: the note changed what you did; noise: it had nothing to do with the task; leave out one that is neither, or that you did not see.")
	fmt.Fprintf(w, "cerne note feedback %s --helped N-x,N-y --noise N-z\n", id)
}
