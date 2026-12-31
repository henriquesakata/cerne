package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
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
			"on this machine is accepted, a linked base's by its id with the base's name (plat:N-0136); the answer stays " +
			"in this project. A new answer replaces the card's earlier one whole, and 'cerne note show' " +
			"counts them per context. The answer is queued and written in the background ('cerne queue'); --wait writes it before answering.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := domain.CanonicalID(args[0])
			h, n := splitInforms(helped), splitInforms(noise)
			done, refusal := queueWrite(cmd, *dir, "note feedback on "+id, func(ctx projCtx) string {
				return app.WaitingNoteFeedback(ctx.repoDir, id, h, n)
			}, func(ctx projCtx) (string, error) {
				return app.EnqueueNoteFeedback(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), id, h, n, time.Now())
			})
			if done {
				return refusal
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			nh, nn, err := app.RecordNoteFeedback(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), id, h, n, time.Now())
			if err != nil {
				return refusedOr(refusal, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "✓ note feedback recorded on %s: %d helped, %d noise\n", id, nh, nn)
			return nil
		},
	}
	cmd.Flags().StringVar(&helped, "helped", "", "comma-separated N- ids that changed what you did (a linked base's with its name: plat:N-0136)")
	cmd.Flags().StringVar(&noise, "noise", "", "comma-separated N- ids that had nothing to do with the task")
	cmd.Flags().Bool("wait", false, waitHelp)
	return cmd
}

// notesPromptMax is how many notes the question lists.
const notesPromptMax = 10

// printCompleteNotes is the read-only question after a complete (F-0710): the
// active notes shown to the card's sessions, the linked bases' after the
// project's (F-0765). It writes nothing, not even a
// delivery (the card is closed, so it would count on the session's next one),
// and is silent without notes, for an epic and on any failure.
func printCompleteNotes(w io.Writer, repoDir, projDir, id string) {
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil || lint.IsEpic(id, all) {
		return
	}
	shown, err := app.ShownNotes(filepath.Dir(repoDir), repoDir, id)
	local, linked := splitShown(projDir, shown)
	if err != nil || len(local)+len(linked) == 0 {
		return
	}
	fmt.Fprintf(w, "Which of these notes helped on %s, and which were noise?\n", id)
	more := 0
	for _, group := range [][]app.ShownNote{local, linked} {
		for i, n := range group {
			if i == notesPromptMax {
				more += len(group) - i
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
	}
	if more > 0 {
		fmt.Fprintf(w, "  and %d more\n", more)
	}
	fmt.Fprintln(w, "helped: the note changed what you did; noise: it had nothing to do with the task; leave out one that is neither, or that you did not see.")
	fmt.Fprintf(w, "cerne note feedback %s --helped N-x,N-y --noise N-z\n", id)
}

// splitShown keeps the active notes of the project, and apart the linked
// bases', titled from their copies; one of a base with no copy here keeps its
// id, and one its copy no longer holds in force is left out.
func splitShown(projDir string, shown []app.ShownNote) (local, linked []app.ShownNote) {
	var bases []app.Base
	opened := false
	for _, n := range shown {
		name, id, ok := domain.SplitQualifiedID(n.ID)
		if !ok {
			if n.Active {
				local = append(local, n)
			}
			continue
		}
		if !opened {
			bases, _ = app.OpenBases(projDir)
			opened = true
		}
		i := slices.IndexFunc(bases, func(b app.Base) bool { return b.Name == name })
		if i < 0 || bases[i].RepoDir == "" {
			n.Title = "(its base cannot be read on this machine)"
		} else {
			note, err := store.LoadNote(bases[i].RepoDir, id)
			if err != nil || note.State != domain.NoteActive {
				continue
			}
			n.Title = domain.QualifyIDs(name, strings.Join(strings.Fields(note.Title), " "))
		}
		linked = append(linked, n)
	}
	return local, linked
}
