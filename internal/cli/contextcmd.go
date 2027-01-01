package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// rejectedNoteHelp is what the help says of a rejected note (F-0815).
const rejectedNoteHelp = "A note two delivered cards called noise since its last change, and no delivered card was helped by, is not " +
	"offered on its own in rings (b) to (d): the ones of (b) and (c) are named in a Left out line of their own. " +
	"It comes back when a card says it helped or its text, title, gist, conditions or components change; a " +
	"linked, always or glossary note stays, and --all lists it. "

// aboutNoteHelp is what the help says of an about: condition (F-0816).
const aboutNoteHelp = "A note with an about: condition comes by a link or a glossary term, else only when the card's title, spec or plan, or its epic's title or spec, has one of its words: the ones a file or a component would bring are counted ('cerne note list --when about'); a note only for its subject is not picked by the card's text. "

// newContextCmd is the task package (E-0005): what a task needs to start, in
// one read, within a budget.
func newContextCmd() *cobra.Command {
	var dir string
	var asJSON, all bool
	var budget int
	var about aboutFlags
	cmd := &cobra.Command{
		Use:   "context <id> | --about <question>",
		Short: "The task package: a task's stage document, its epic and what informs it, within a token budget",
		Long: "Prints what a feature, epic, task or bug needs to start: its document of the stage (the spec, then the " +
			"plan, in development) whole, its errata when it has any, then the line naming its other documents as 'cerne show' prints it for an open card, its epic, " +
			"and its neighbourhood in six rings — (a) what its documents and its " +
			"epic's link by [[id]] or what informs them; (b) active notes whose edit: trigger or cited file matches a " +
			"path its spec or plan cites; (c) active notes sharing a component, the least used first, without the ones only for their subject nor, with or without a plan, the ones with an edit: or bash: condition, which come when the file is edited or the command runs, unless one helped a delivered card that got it by that component: all are counted at the close, with the command that lists them; (d) up to five " +
			"active notes, first the ones that served the delivered cards most like it by title and problem, each naming that card, then the ones the search index ranks for its title and problem; (e) the glossary notes whose term or forbidden word its title, spec or plan uses, listed after (a) and cut after (d), (c) and (b); (f) up to ten notes that hold in every card, listed first and never cut. The active notes and decisions of ring " +
			"(a), which the author linked, come with their body and errata; every other item is an id, a title and a one-line " +
			"gist — read a body with 'cerne show <id>'. " +
			"Up to three delivered cards like it follow as precedents (rework, critic passes, Gauntlet rounds, cerne failures, " +
			"notes the learnings triage kept); the budget never cuts them. " +
			"A note of rings (b) and (c) that delivered cards answered noise for (the siblings of an open epic, or the " +
			"cards that got it in the same context in the last 30 days, from this machine's log) is left out and named in " +
			"a Left out line; --all lists it. In ring (c) what already helped in that component comes first and what was " +
			"left unread last. A linked note is never left out. " + rejectedNoteHelp + aboutNoteHelp +
			"A note whose rule a check enforces before the push ('cerne note check') comes only when linked: the package counts them and --all lists them in their rings. " +
			"With linked bases ('cerne backend link'), one active note of each, up to five, follows in a block of their own, " +
			"each id with the base's name: the one the base's index ranks best for the card's " +
			"title and whole spec, each line saying the shared component and the words that matched; the project's rules " +
			"hold first, then the bases in the configured order. The budget cuts this " +
			"block before any ring. " +
			"It closes with the counts of what shares a component and " +
			"stays on demand. Past --budget (estimated tokens) the items of rings (d), (c) and (b) leave first, then " +
			"the ring (a) bodies, the longest first; only then what is left drops to id and title, and the ring (a) " +
			"items leave last; the document and its errata are never cut. Reads the local clone and index as they are: " +
			"no network, no model. --json for structured output.\n\n" +
			"Before a card exists, --about <question> (repeatable, 2 to 4 short questions) prints one package instead: " +
			"the notes, decisions and runbooks in force that answer them, each once, under the question that brought it, " +
			"up to three delivered cards like each question, and up to three titles of what else cerne search shows " +
			"for it; a question nothing in force answers says so. --file <path> " +
			"(repeatable) adds the notes tied to a file of the project.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			about.dir, about.budget, about.asJSON, about.all = dir, budget, asJSON, all
			asked := cmd.Flags().Changed("about")
			if err := checkContextArgs(args, asked, about); err != nil {
				return err
			}
			if asked {
				return runContextAbout(cmd, about)
			}
			return runContextCard(cmd, dir, args[0], budget, asJSON, all)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().IntVar(&budget, "budget", app.DefaultContextBudget, "ceiling in estimated tokens (~4 bytes each)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.Flags().StringArrayVar(&about.questions, "about", nil, "ask what the base knows, with no card id (repeatable)")
	cmd.Flags().StringArrayVar(&about.files, "file", nil, "with --about, add the notes tied to this file, its path relative to the project root or absolute (repeatable)")
	cmd.Flags().BoolVar(&all, "all", false, "every note of the neighbourhood, also those delivered cards called noise, those a check covers and those that wait for their file or command, in the usual order")
	return cmd
}

// runContextCard prints the package of card id.
func runContextCard(cmd *cobra.Command, dir, id string, budget int, asJSON, all bool) error {
	// Each list and the event log are read once (F-0800). Also inside cerne mcp:
	// its project tools run one at a time, and what is kept ends with the call.
	defer store.Remember()()
	// The cached clone as it is (resolvePaths): no fetch, so no network
	// and the time budget of criterion 15 (E-0005).
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	// The context the binding point gives each note (F-0717): read from its
	// index, since the package's glossary ring claims notes the index lists by
	// path or component. A note outside the index has none.
	index, _ := app.TaskIndex(ctx.repoDir, id, nil) // on error, no context (N-0021)
	contexts := indexContexts(index, id)
	// The linked bases are read from the copies this machine has: no
	// network (F-0765).
	bases, notices := app.OpenBases(ctx.projDir)
	linked := app.RankLinkedNotes(ctx.repoDir, id, bases, notices)
	markFailedIndexes(cmd, bases, linked.Failed)
	maps.Copy(contexts, linked.Contexts())
	cut := app.PackCut{All: all} // --all leaves nothing out (F-0743)
	if !all {
		cut = app.PackNoteCut(filepath.Dir(ctx.repoDir), ctx.repoDir, id, contexts, time.Now())
		_, _, writes := caller(cmd)
		cut.Covered = app.CoveredNotes(filepath.Dir(ctx.repoDir), ctx.repoDir, ctx.projDir, nil, writes)
	}
	cut.Linked = &linked
	p, err := app.TaskContextCut(ctx.repoDir, id, budget, cut)
	if err != nil {
		return err
	}
	for _, it := range p.Items {
		if it.Ring == "d" { // the text brought it, whatever else the index knows of it
			delete(contexts, it.ID)
		}
	}
	if _, _, writes := caller(cmd); writes {
		app.RecordHeldNotes(filepath.Dir(ctx.repoDir), time.Now(), p.ID, app.ClaudeSession(), p.Held)
	}
	given := slices.Clone(p.Items)
	for _, it := range p.Linked {
		given = append(given, app.ContextItem{ID: it.ID, Kind: it.Kind})
	}
	recordContextDeliveries(cmd, ctx.repoDir, id, given, contexts)
	recordRead(cmd, ctx.repoDir, p.ID)
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		return enc.Encode(p)
	}
	_, err = fmt.Fprint(cmd.OutOrStdout(), p.Text())
	return err
}
