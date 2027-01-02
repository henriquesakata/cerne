package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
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
	var helped, star, noise, about []string
	var skip string
	cmd := &cobra.Command{
		Use:   "feedback <card-id>",
		Short: "Say which notes helped on a concluded card and which were noise",
		Long: "Records, for an implemented or done feature, bug or task, which of the notes shown to its sessions " +
			"helped (changed what you did) and which were noise (nothing to do with the task); leave out one that is " +
			"neither, or that neither you nor a subagent of yours saw. 'cerne feature complete' lists the notes. --star N-1,N-2 marks the notes without which you would have made a mistake or redone work: a star is a help too, " +
			"and counts more. A note shown to the card on this machine is accepted, and one the card or a subagent of it " +
			"read without cerne showing it (found by search, answered by ask, opened by id), a linked base's by its id with " +
			"the base's name (plat:N-0136); the answer stays in this project. A new answer replaces the card's earlier one whole, and 'cerne note show' " +
			"counts them per context. --about N-x=word,synonym, for a note of --noise, puts about: on it in the same commit " +
			"(a word of this card, or common to more than 15% of the delivered ones, is refused). " +
			"--skip-learnings \"<why>\" also answers the learnings question of the complete, as " +
			"'cerne feature learnings --skip' does: all of it is written or nothing. The answer is queued and written in the background ('cerne queue'); --wait writes it before answering.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			skip = strings.TrimSpace(skip)
			if cmd.Flags().Changed("skip-learnings") && skip == "" {
				return errors.New("--skip-learnings wants the reason nothing is durable")
			}
			list := func(v []string) []string { return splitInforms(strings.Join(v, ",")) }
			return runNoteFeedback(cmd, *dir, domain.CanonicalID(args[0]), list(helped), list(noise), list(star), skip, about)
		},
	}
	cmd.Flags().StringArrayVar(&helped, "helped", nil, "comma-separated N- ids that changed what you did (a linked base's with its name: plat:N-0136; repeatable)")
	cmd.Flags().StringArrayVar(&star, "star", nil, "comma-separated N- ids without which you would have made a mistake or redone work; a star is a help too (repeatable)")
	cmd.Flags().StringArrayVar(&noise, "noise", nil, "comma-separated N- ids that had nothing to do with the task (repeatable)")
	cmd.Flags().StringVar(&skip, "skip-learnings", "", "also record, in the same commit, that nothing in the card's learnings is durable, and why")
	cmd.Flags().StringArrayVar(&about, "about", nil, "N-x=word,synonym: the subject of a --noise note, which then shows only in cards that deal with it (repeatable)")
	cmd.Flags().Bool("wait", false, waitHelp)
	return cmd
}

// runNoteFeedback queues the answer when it can, and else writes it on the spot,
// as it does with one that gives notes their subject: an older cerne draining
// the queue would lose it.
func runNoteFeedback(cmd *cobra.Command, dir, id string, helped, noise, star []string, skip string, about []string) error {
	words, err := subjectWords(about)
	if err != nil {
		return err
	}
	what, also := "note feedback on "+id, ""
	if skip != "" {
		what, also = "note feedback and learnings skip on "+id, "; learnings marked as triaged"
	}
	var refusal error
	if len(words) == 0 {
		var done bool
		done, refusal = queueWrite(cmd, dir, what, func(ctx projCtx) string {
			return app.WaitingNoteFeedback(ctx.repoDir, id, helped, noise, skip, star...)
		}, func(ctx projCtx) (string, error) {
			return app.EnqueueNoteFeedback(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), id, helped, noise, skip, time.Now(), star...)
		})
		if done {
			return refusal
		}
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	nh, nn, changed, err := app.RecordNoteFeedback(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), id, helped, noise, skip, words, time.Now(), star...)
	if err != nil {
		return refusedOr(refusal, err)
	}
	w := cmd.OutOrStdout()
	fmt.Fprintf(w, "✓ note feedback recorded on %s: %d helped%s, %d noise%s\n", id, nh, starsGiven(star), nn, also)
	printNoteWhen(w, ctx.repoDir, changed)
	printSubjectNotes(w, ctx.repoDir, words)
	return nil
}

// starsGiven says how many notes of star an answer gave one to; "" for none.
func starsGiven(star []string) string {
	given := map[string]bool{}
	for _, n := range star {
		given[domain.CanonicalID(n)] = true
	}
	if len(given) == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d with a star)", len(given))
}

// subjectWords reads the --about values: the subject words of each note.
func subjectWords(about []string) (map[string][]string, error) {
	words := map[string][]string{}
	for _, a := range about {
		note, list, ok := strings.Cut(a, "=")
		if !ok || strings.TrimSpace(note) == "" || strings.TrimSpace(list) == "" {
			return nil, fmt.Errorf("--about %q: pass N-x=word,synonym", a)
		}
		note = domain.CanonicalID(strings.TrimSpace(note))
		words[note] = append(words[note], strings.Split(list, ",")...)
	}
	return words, nil
}

// printSubjectNotes says how many other notes speak of each subject given, for
// the agent to ask the person.
func printSubjectNotes(w io.Writer, repoDir string, words map[string][]string) {
	for _, note := range slices.Sorted(maps.Keys(words)) {
		subject, err := domain.NormalizeNoteTriggers([]string{domain.AboutTrigger(words[note])})
		if err != nil {
			continue
		}
		list := domain.AboutWords(subject)
		if others, _, err := app.NotesOfSubject(repoDir, list); err == nil && len(others) > 0 {
			fmt.Fprintf(w, "other notes that speak of it: %d. Ask the person whether they take the subject too: cerne note about %s\n", len(others), strings.Join(list, ","))
		}
	}
}

// notesPromptMax is how many notes the question lists.
const notesPromptMax = 10

// printCompleteQuestions asks what a complete still wants of the agent: the
// card's learnings and the notes it was shown. When both are asked, one command
// answers both (F-0805).
func printCompleteQuestions(w io.Writer, repoDir, projDir, id string) {
	local, linked := completeNotes(repoDir, projDir, id)
	pending := printCompleteLearnings(w, repoDir, projDir, id, len(local)+len(linked) > 0)
	printCompleteNotes(w, id, local, linked, pending)
}

// completeNotes are the active notes shown to the card's sessions, the linked
// bases' apart (F-0765): none for an epic and on any failure. Reading them
// records no delivery (the card is closed, so it would count on the session's
// next one).
func completeNotes(repoDir, projDir, id string) (local, linked []app.ShownNote) {
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil || lint.IsEpic(id, all) {
		return nil, nil
	}
	shown, err := app.ShownNotes(filepath.Dir(repoDir), repoDir, id)
	if err != nil {
		return nil, nil
	}
	return splitShown(projDir, shown)
}

// printCompleteNotes is the read-only question after a complete (F-0710),
// silent without notes; learnings says their question is open too.
func printCompleteNotes(w io.Writer, id string, local, linked []app.ShownNote, learnings bool) {
	if len(local)+len(linked) == 0 {
		return
	}
	fmt.Fprintf(w, "Which of these notes helped on %s, and which were noise?\n", id)
	var delivered [2][]app.ShownNote
	var read []app.ShownNote
	for i, group := range [][]app.ShownNote{local, linked} {
		for _, n := range group {
			if n.Unshown {
				read = append(read, n)
			} else {
				delivered[i] = append(delivered[i], n)
			}
		}
	}
	printAskedNotes(w, delivered[0], delivered[1])
	if len(read) > 0 {
		fmt.Fprintln(w, "read by you or a subagent, without cerne showing them; they count the same:")
		printAskedNotes(w, read)
	}
	fmt.Fprintln(w, "helped: the note changed what you did; noise: it had nothing to do with the task; leave out one that is neither, or that neither you nor a subagent of yours saw.")
	command := "cerne note feedback " + id + " --helped N-x,N-y --noise N-z"
	if learnings {
		fmt.Fprintln(w, "one command answers both; leave --skip-learnings out if you recorded a learning:")
		command += ` --skip-learnings "<why nothing is durable>"`
	}
	fmt.Fprintln(w, command)
	fmt.Fprintln(w, "add --star N-x,N-y for a note without which you would have made a mistake or redone work: it counts more than a help. "+
		"Leave it out when there is none. A note only a subagent used: answer by its report.")
	fmt.Fprintln(w, `add --about "N-z=word,synonym" when the noise is about one subject: the note then shows only in cards that deal with it.`)
}

// printAskedNotes lists up to notesPromptMax notes of each group, each with how
// the card got it, and counts the rest of them all.
func printAskedNotes(w io.Writer, groups ...[]app.ShownNote) {
	more := 0
	for _, group := range groups {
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
			if n.SubagentsOnly { // who answers did not see it (F-0823)
				how += ", to subagents only"
			}
			fmt.Fprintf(w, "  %s  %s  (%s)\n", n.ID, n.Title, how)
		}
	}
	if more > 0 {
		fmt.Fprintf(w, "  and %d more\n", more)
	}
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
