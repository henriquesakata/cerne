package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// errDreamOff: dream.enabled is the project owner's switch (F-0618).
var errDreamOff = errors.New("dream.enabled is off")

// errDreamCardsOff: reading the delivered cards spends tokens, so it is the owner's switch (F-0698).
var errDreamCardsOff = errors.New("--cards-since needs dream.delivered_cards on")

// The delegation handoff files, like links'.
const (
	dreamPromptRel = ".docs/dream/.pending/prompt.md"
	dreamAnswerRel = ".docs/dream/.pending/proposals.json"
)

func newDreamCmd() *cobra.Command {
	var dir, from, cardsSince, lessons string
	var days int
	var yes, ingest, notes, due bool
	cmd := &cobra.Command{
		Use:   "dream",
		Short: "Look across the project's recent sessions for what repeats and propose changes to the notes (needs dream.enabled on)",
		Long: "With --notes it reviews the notes instead (see the end). Without it, it reads the Claude Code sessions of this project (its main checkout and its worktrees) of the last --days days (default 7) and builds one " +
			"digest per session: what the person typed, the agent's last reply of each turn, the tool calls that failed, the searches that found nothing and the notes the agent was given. " +
			"Secret-shaped text is redacted before anything leaves the digest. In delegation mode it writes " + dreamPromptRel + " for the host agent to answer into " +
			dreamAnswerRel + ", then 'cerne dream --ingest' reads it; with a model mode it asks the LLM itself, after showing a token estimate (--yes skips the question). " +
			"With dream.review_feedback on it also reads the review comments of the PRs merged in the window, through the [delivery] forge, and counts each PR as one more source (pr:<n>); a forge that does not answer leaves the pass with the sessions and the output says how many PRs were left out. " +
			"With dream.delivered_cards on it also reads the cards delivered in the window (or since --cards-since DATE): the learning items of each result and what the delivery went through, from the backend alone, each card one more source (card:<id>); accepting a proposal then links the note to those cards, which takes them off 'cerne feature learnings'. " +
			"A proposal reaches the queue only if it cites at least 3 sessions, PRs or cards and every excerpt is literally in the digest of its session. Nothing changes until a person " +
			"runs 'cerne dream accept <n>'. It spends tokens, so the project owner turns it on (cerne settings set dream.enabled true --scope project).\n\n" +
			"--notes cleans up the project's notes: it writes every active note, whole, with its use on this machine and the files that cite it, in as many .docs/dream/.pending/notes-<i>.md parts as they need, " +
			"for the host agent to open the code and answer each into notes-<i>.json with the notes to retire, merge, shorten or move, the rules a test, a lint rule or a hook could check, and the texts that contradict each other (it also reads the instruction files and what each decision decides); 'cerne dream --notes --ingest' then checks every quoted proof and queues what holds. It reads no session.\n\n" +
			"--notes --due is the short one, to run often, and the way for the notes with no condition: run it again until none is left. It takes 15 notes at most. First the ones that, since a pass read them or their triggers or components changed, two cards or more called noise at their moment (and more than the ones they helped), or two cards or more missed or learned again; " +
			"then the notes with no condition (about: alone is none), the ones more cards got first. " +
			"Noise at its moment is from a card the file or command reminder brought the note to; noise before it, on a note with an edit: or bash: condition, does not count here. " +
			"It asks only where each should show up, and may add about:<word> for a note narrower than its moment, in .docs/dream/.pending/due-1.md, answered into due-1.json; 'cerne dream --notes --due --ingest' queues it by the same checks, and the next run brings the next ones. Neither pass clears the other's files. " +
			"'cerne next' says when dream.notes_due notes are in the wrong place (default 5) or 10 have no condition. Run the whole pass to retire, merge or shorten notes.\n\n" +
			"--lessons <component> writes the lessons page of a component: what tends to go wrong, what worked, what was tried and abandoned and what is not known yet, from the experience of its delivered cards and the reasons of its rejected ones (at least 20 cards with experience). It says how many cards and tokens first. Every line cites the cards that prove it, and one that cites a card it did not read is dropped. The page is one proposal and holds only once a person accepts it; then 'cerne search', 'cerne ask' and the Experiences screen bring it, and 'cerne show wiki:lessons/<component>' prints it. 'cerne dream pending' says when 10 cards were delivered since.\n\n" +
			"In delegation, a pass run by an agent whose session has no open work opens one for its cost, and the --ingest that concludes it closes it; cerne ui shows what each pass cost and changed (Costs, Agent usage, Dashboard).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if due && !notes {
				return errors.New("--due is of the pass over the notes: run 'cerne dream --notes --due'")
			}
			if notes {
				return runDreamNotes(cmd, dir, ingest, due)
			}
			if cmd.Flags().Changed("lessons") {
				return runDreamLessons(cmd, dir, lessons, ingest, yes)
			}
			return runDream(cmd, dir, days, ingest, from, cardsSince, yes)
		},
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.Flags().IntVar(&days, "days", 7, "how many days of sessions to read (1 to 365)")
	cmd.Flags().StringVar(&cardsSince, "cards-since", "", "with dream.delivered_cards on, read the cards delivered since this date (YYYY-MM-DD) instead of the last --days")
	cmd.Flags().BoolVar(&yes, "yes", false, "send without asking for confirmation (model modes)")
	cmd.Flags().BoolVar(&ingest, "ingest", false, "queue the agent's answer from "+dreamAnswerRel+" (delegation mode)")
	cmd.Flags().BoolVar(&notes, "notes", false, "review the active notes instead of the sessions: propose to retire, merge, shorten or move them")
	cmd.Flags().BoolVar(&due, "due", false, "with --notes, 15 at most of the notes the cards showed in the wrong place since their last review, then of the ones with no condition: propose where each should show up")
	cmd.Flags().StringVar(&from, "from", "", "with --ingest, read the answer from this file, or - for stdin")
	for _, f := range []string{"days", "cards-since", "from", "yes"} {
		cmd.MarkFlagsMutuallyExclusive("notes", f) // they shape the pass over the sessions
	}
	cmd.Flags().StringVar(&lessons, "lessons", "", "propose the lessons page of this component from its delivered and rejected cards")
	for _, f := range []string{"notes", "days", "cards-since", "from"} {
		cmd.MarkFlagsMutuallyExclusive("lessons", f)
	}
	cmd.AddCommand(newDreamPendingCmd(&dir), newDreamAcceptCmd(&dir), newDreamRejectCmd(&dir), verbs.MarkLocal(newDreamForgetCmd(&dir)))
	return cmd
}

// dreamProject is the project a pass runs on, refused while its owner has not
// turned dream.enabled on.
func dreamProject(dir string) (projCtx, error) {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return ctx, err
	}
	on, err := project.DreamEnabled(ctx.projDir)
	if err != nil {
		return ctx, err
	}
	if !on {
		return ctx, project.WithElsewhere(fmt.Errorf("%w — the project owner turns it on with 'cerne settings set dream.enabled true --scope project'", errDreamOff), ctx.projDir, "dream.enabled")
	}
	return ctx, nil
}

func runDream(cmd *cobra.Command, dir string, days int, ingest bool, from, cardsSince string, yes bool) error {
	if days < 1 || days > 365 {
		return fmt.Errorf("--days must be a whole number from 1 to 365, got %d", days)
	}
	ctx, err := dreamProject(dir)
	if err != nil {
		return err
	}
	cardsOn := project.DreamDeliveredCards(ctx.projDir)
	var cardsFrom time.Time
	if cardsSince != "" {
		if !cardsOn {
			return project.WithElsewhere(fmt.Errorf("%w — the project owner turns it on with 'cerne settings set dream.delivered_cards true --scope project'", errDreamCardsOff), ctx.projDir, "dream.delivered_cards")
		}
		if cardsFrom, err = time.Parse("2006-01-02", cardsSince); err != nil {
			return fmt.Errorf("--cards-since must be a date as YYYY-MM-DD, got %q", cardsSince)
		}
	}
	cacheDir := filepath.Dir(ctx.repoDir)
	instr, err := harness.ProjectInstructionFiles(ctx.projDir)
	if err != nil {
		return err
	}
	if ingest {
		pass, err := app.LoadDreamPass(cacheDir)
		if err != nil {
			return fmt.Errorf("%w — run 'cerne dream' first", err)
		}
		data, err := readDreamAnswer(cmd, ctx.projDir, from)
		if err != nil {
			return err
		}
		if err := ingestDream(cmd, ctx, cacheDir, pass, instr, string(data), delegatedRun(pass.DreamCarrier, pass.Until.UTC().Format(time.RFC3339Nano))); err != nil {
			return err
		}
		closeDreamWork(cmd, ctx, pass.DreamCarrier)
		return nil
	}

	pass, err := app.BuildDreamPass(cacheDir, ctx.projDir, cost.ClaudeRoots(), time.Now(), days)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if project.DreamReviewFeedback(ctx.projDir) {
		bg := cmd.Context()
		if bg == nil {
			bg = context.Background()
		}
		app.AddDreamPRs(bg, &pass, ctx.cfg, ctx.projDir, ctx.repoDir)
		fmt.Fprintln(out, dreamPRLine(pass))
	}
	if cardsOn {
		if cardsFrom.IsZero() {
			cardsFrom = pass.Since
		}
		app.AddDreamCards(&pass, ctx.repoDir, cardsFrom)
		fmt.Fprintf(out, "Delivered cards: %d read, %d with text.\n", pass.Cards, pass.CardsWithText)
	}
	if project.DreamShareDigests(ctx.projDir) {
		n, skipped, err := app.ShareDreamDigests(ctx.repoDir, ctx.projDir, cacheDir, pass)
		if len(skipped) > 0 {
			fmt.Fprintf(out, "Not shared (the session id cannot be a file name): %s.\n", strings.Join(skipped, ", "))
		}
		if err != nil {
			fmt.Fprintf(out, "Session digests not shared: %s.\n", err)
		} else if n > 0 {
			fmt.Fprintf(out, "Shared %d session digest(s) to the backend (dream/digests/%s). 'cerne dream forget' removes them from its current state.\n", n, app.MachineActor())
		}
	}
	// The digests other machines shared count whether or not this one shares.
	app.AddRemoteDreamDigests(&pass, ctx.repoDir)
	if pass.Remote > 0 || pass.RemoteWhy != "" {
		line := fmt.Sprintf("Other machines: %d digest(s) read", pass.Remote)
		if pass.RemoteLeftOut > 0 {
			line += fmt.Sprintf(", %d left out", pass.RemoteLeftOut)
		}
		if pass.RemoteWhy != "" {
			line += " (" + pass.RemoteWhy + ")"
		}
		fmt.Fprintln(out, line+".")
	}
	if len(pass.Sessions) == 0 {
		what := fmt.Sprintf("%d session(s)", pass.Read)
		if pass.PRs > 0 {
			what += fmt.Sprintf(" and %d merged PR(s)", pass.PRs)
		}
		if pass.Cards > 0 {
			what += fmt.Sprintf(" and %d delivered card(s)", pass.Cards)
		}
		fmt.Fprintf(out, "Nothing to read: %s of this project in the last %d days, none with anything to digest.\n", what, days)
		// no event in the backend: the local cache remembers it, so 'cerne next' stops reminding
		return app.RecordEmptyDreamPass(cacheDir, time.Now())
	}
	prev, _ := app.LoadDreamPass(cacheDir) // none yet: nothing to reuse
	if err := app.SaveDreamPass(cacheDir, pass); err != nil {
		return err
	}
	notes, err := store.LoadAllNotes(ctx.repoDir)
	if err != nil {
		return err
	}
	pass.Runbooks = app.DreamRunbookLines(ctx.repoDir)
	prompt := app.BuildDreamPrompt(store.DocsLanguage(ctx.repoDir), pass, instr, notes, project.DreamFocus(ctx.projDir), dreamAnswerRel)
	mode := llm.ResolveMode(ctx.cfg.LLM.Mode)
	if mode == llm.ModeDelegation {
		path := filepath.Join(ctx.projDir, filepath.FromSlash(dreamPromptRel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(prompt), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(out, "%d session(s) read, %d digested. Prompt at %s.\n", pass.Read, len(pass.Sessions), dreamPromptRel)
		fmt.Fprintf(out, "Answer it into %s and run 'cerne dream --ingest'.\n", dreamAnswerRel)
		carrier, line := carryDreamPass(cmd, ctx, false, prev.DreamCarrier)
		if carrier.Work == "" {
			return nil
		}
		pass.DreamCarrier = carrier
		if err := app.SaveDreamPass(cacheDir, pass); err != nil {
			return err
		}
		if line != "" {
			fmt.Fprintln(out, line) // last: a cut output keeps it for the bind hook
		}
		return nil
	}

	fmt.Fprintf(out, "%d session(s) read, %d digested, ~%d tokens (estimate: half of the characters sent, plus room for the answer", pass.Read, len(pass.Sessions), app.EstimateLinkTokens([]string{prompt}))
	if linksCLIAgent(mode) {
		fmt.Fprintf(out, "; requests %s makes on its own are not counted", mode)
	}
	fmt.Fprintln(out, ").")
	if ok, err := confirmDream(cmd, yes); !ok || err != nil {
		return err
	}
	prov, err := llm.NewProvider(ctx.cfg.LLM)
	if err != nil {
		return err
	}
	reply, run, err := completeDream(cmd.Context(), prov, mode, prompt)
	if err != nil {
		return err
	}
	return ingestDream(cmd, ctx, cacheDir, pass, instr, reply, run)
}

// confirmDream asks before a pass spends tokens in a model mode; yes skips it.
func confirmDream(cmd *cobra.Command, yes bool) (bool, error) {
	if yes {
		return true, nil
	}
	in, out := cmd.InOrStdin(), cmd.OutOrStdout()
	if !linksInteractive(in) {
		fmt.Fprintln(out, "Nothing sent: add --yes to proceed.")
		return false, nil
	}
	fmt.Fprint(out, "Proceed? [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		fmt.Fprintln(out, "Cancelled.")
		return false, nil
	}
	return true, nil
}

// dreamPRLine says how many PRs the pass read and, when the forge left some
// out or was not asked, why (F-0632).
func dreamPRLine(pass app.DreamPass) string {
	switch {
	case pass.PRs == 0 && pass.PRsWhy != "":
		return fmt.Sprintf("PR reviews: not read (%s).", pass.PRsWhy)
	case pass.PRsWhy != "":
		return fmt.Sprintf("PR reviews: %d read, %d left out (%s).", pass.PRs, pass.PRsLeftOut, pass.PRsWhy)
	}
	return fmt.Sprintf("PR reviews: %d read, 0 left out.", pass.PRs)
}

func readDreamAnswer(cmd *cobra.Command, projDir, from string) ([]byte, error) {
	if from == "-" {
		body, err := readOptionalBody(cmd, "") // a terminal or a silent pipe reads as empty (F-0157)
		return []byte(body), err
	}
	path := filepath.Join(projDir, filepath.FromSlash(dreamAnswerRel))
	if from != "" {
		path = from
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the answer at %s: %w — run 'cerne dream' first", path, err)
	}
	return data, nil
}

// ingestDream parses the answer, queues what passes every check and prints
// the outcome.
func ingestDream(cmd *cobra.Command, ctx projCtx, cacheDir string, pass app.DreamPass, instr []lint.InstructionFile, reply string, run app.DreamRun) error {
	raw, err := app.ParseDreamProposals(reply)
	if err != nil {
		return err
	}
	got, err := app.IngestDream(ctx.repoDir, ctx.projDir, cacheDir, pass, instr, raw, run, time.Now())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Queued %d project and %d personal proposal(s) from %d received, over %d session(s) read.", len(got.Project), len(got.Personal), got.Received, pass.Read)
	if len(got.Dropped) > 0 {
		fmt.Fprintf(out, " Dropped: %s.", app.DreamDroppedText(got.Dropped))
	}
	fmt.Fprintln(out)
	if len(got.Project)+len(got.Personal) > 0 {
		fmt.Fprintln(out, "Review them with 'cerne dream pending'.")
	}
	printDreamLeftOut(out, got.LeftOut, got.LeftOutTotal)
	return nil
}

// printDreamLeftOut lists what a pass saw and did not propose: the person
// learns it was seen (F-0618 crit. 16).
func printDreamLeftOut(out io.Writer, left []app.DreamLeftOut, total int) {
	if total == 0 {
		return
	}
	fmt.Fprintf(out, "Left out by the pass (%d):\n", total)
	for _, l := range left {
		if l.Reason == "" {
			fmt.Fprintf(out, "  - %s\n", l.Text)
			continue
		}
		fmt.Fprintf(out, "  - %s: %s\n", l.Text, l.Reason)
	}
	if more := total - len(left); more > 0 {
		fmt.Fprintf(out, "  and %d more\n", more)
	}
}

func newDreamPendingCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "pending",
		Short: "List the open dream proposals with their count",
		Long: "Lists the open proposals of the project's queue and of this machine's personal one: number, kind, target, in how many sessions " +
			"the pattern showed up, and the start of the text. One of the pass over the notes (cerne dream --notes) shows its reason, its proof, what the new text leaves out, the use of the note, who still cites it, and the text before and after; " +
			"one of kind conflict shows the question, what each of the two sides says and what follows from each choice, \"each in its case\" among them when the proposal says the case; " +
			"those that only say when a note holds come first, grouped by the condition, one line per note with the evidence and in how many past cards it would have fired, and the command that accepts the group; another of kind trigger shows its triggers and components before and after instead of text; one of kind runbook shows the procedure it creates and what stays as a note; the sums of that pass open the list. A proposal of that pass whose note changed since, or any that would take out a note no longer active, is marked stale and goes last. A personal proposal is marked: it lives only in this project's local cache. --json for structured output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			instr, _ := harness.ProjectInstructionFiles(ctx.projDir) // unreadable: an instruction shows no current line
			queue, err := app.DreamQueueOf(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), instr)
			if err != nil {
				return err
			}
			open := queue.Proposals
			out := cmd.OutOrStdout()
			if asJSON {
				if open == nil {
					open = []app.DreamView{}
				}
				printLessonsDue(cmd.ErrOrStderr(), queue.LessonsDue)
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(open)
			}
			if len(open) == 0 {
				fmt.Fprintln(out, "No open dream proposals.")
				printLessonsDue(out, queue.LessonsDue)
				return nil
			}
			printDreamNotesSums(out, open)
			defer printLessonsDue(out, queue.LessonsDue)
			for _, v := range printDreamConditions(out, open) {
				if v.Kind == "lessons" && !v.Stale() {
					printLessons(cmd, v)
					continue
				}
				if v.From == store.DreamFromNotes || v.Stale() {
					printDreamNote(out, v)
					continue
				}
				p := v.DreamProposal
				scope := ""
				if p.Scope == "personal" {
					scope = "  personal (this machine only)"
				}
				target := ""
				if p.Target != "" {
					target = "  " + p.Target
				}
				fmt.Fprintf(out, "#%s  %s%s%s  %s  %s\n", app.DreamLabel(p), p.Kind, target, scope, dreamSources(p), dreamStart(p.Text))
				if p.Kind == "runbook" { // the whole procedure is what a person decides
					fmt.Fprintf(out, "    %s\n      | %s\n", p.Title, indentLines(p.Text))
				}
				for _, e := range p.Excerpts {
					switch {
					case e.URL != "":
						fmt.Fprintf(out, "    %s  %s: %q\n", e.Session, e.URL, e.Text)
					case e.Machine != "":
						fmt.Fprintf(out, "    %s  machine %s: %q\n", e.Session, e.Machine, e.Text)
					default: // a session of this machine (F-0633): its origin is the id alone
						fmt.Fprintf(out, "    %s: %q\n", e.Session, e.Text)
					}
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the proposals as JSON")
	return cmd
}

// indentLines sets a text under the "      | " of its first line.
func indentLines(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n      | ")
}

// dreamSources is "N sessions", or, with PRs among the sources, "N sources
// (a session(s), b PR(s))" (F-0632).
func dreamSources(p store.DreamProposal) string {
	prs, cards := 0, 0
	for _, id := range p.Sessions {
		switch {
		case strings.HasPrefix(id, "pr:"):
			prs++
		case strings.HasPrefix(id, "card:"):
			cards++
		}
	}
	if prs+cards == 0 {
		return fmt.Sprintf("%d sessions", p.Count)
	}
	plural := func(n int, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	parts := []string{plural(p.Count-prs-cards, "session", "sessions")}
	if prs > 0 {
		parts = append(parts, plural(prs, "PR", "PRs"))
	}
	if cards > 0 {
		parts = append(parts, plural(cards, "card", "cards"))
	}
	return fmt.Sprintf("%d sources (%s)", p.Count, strings.Join(parts, ", "))
}

// dreamStart is the first 80 characters of a text on one line.
func dreamStart(text string) string {
	r := []rune(strings.Join(strings.Fields(text), " "))
	if len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return string(r)
}

func newDreamAcceptCmd(dir *string) *cobra.Command {
	var keep, module, capability string
	cmd := &cobra.Command{
		Use:   "accept <n|pN>...",
		Short: "Accept dream proposals: apply each by the operation of its kind (a person decides)",
		Long: "Applies proposal <n> (p<N> for a personal one: the two queues number apart) by the operation that already exists for its kind: a new note, an erratum, a replacement, a merge, a retirement, a trigger change or a runbook. " +
			"The note it makes or changes records the proposal and the sessions it came from. A personal proposal creates nothing: " +
			"it prints the text to keep in your agent's memory and the folder of that memory. An out-of-date instruction proposal replaces " +
			"only the quoted line of the instruction file in the working tree, prints the diff and commits nothing; it refuses when the line is gone. " +
			"Several numbers (cerne dream accept 3 5 7) are applied one by one, each in its own commit: one that fails is said and does not stop the others, and the command ends in error. " +
			"A proposal of kind check is a rule of a note that a machine could confirm: it opens a candidate card for the check, linked to the note, and the note stays. In a project with modules, the card takes the one the note, the place or the cards the note informs say; when nothing says it, or to say another, --module <module>. In a project with capabilities, it takes the ones the cards the note informs have in common, and else --capability C-…. " +
			"A proposal of kind conflict is two texts that contradict each other: it takes --keep <side> and corrects the other side when it is a note; a decision or an instruction file that lost is not changed, and the command says what to edit. When each holds in one case and the proposal says which, --keep both rewrites each with it, the two notes in one commit. When there is no contradiction, reject it. " +
			"A proposal of 'cerne dream --notes' whose note changed since the pass, or any that would take out a note no longer active, is stale and refused. Only a person runs it.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			refs, err := dreamRefs(args)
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
			if keep != "" && len(refs) > 1 {
				return fmt.Errorf("%w: --keep takes a side of one contradiction: accept one proposal at a time; nothing was changed", app.ErrDreamKeep)
			}
			if module != "" && len(refs) > 1 {
				return fmt.Errorf("--module is of the card one check opens: accept one proposal at a time; nothing was changed")
			}
			if capability != "" && len(refs) > 1 {
				return fmt.Errorf("--capability is of the card one check opens: accept one proposal at a time; nothing was changed")
			}
			return acceptDreams(cmd.OutOrStdout(), refs, func(ref string) (app.DreamAccepted, error) {
				return app.AcceptDream(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), instr, ref, keep, module, capability)
			})
		},
	}
	cmd.Flags().StringVar(&keep, "keep", "", "for a conflict proposal: the side that holds (a note or decision id or an instruction file), or both, when each holds in its case")
	cmd.Flags().StringVar(&module, "module", "", "for a check proposal: the module of the card it opens")
	cmd.Flags().StringVar(&capability, "capability", "", "for a check proposal: the capability (C-…) of the card it opens")
	return cmd
}

// printDreamAccepted says what one accepted proposal did.
func printDreamAccepted(out io.Writer, got app.DreamAccepted) {
	p := got.Proposal
	switch {
	case p.Scope == "personal":
		fmt.Fprintf(out, "#%s accepted (personal): no note was created and nothing was written to the backend.\n", app.DreamLabel(p))
		fmt.Fprintf(out, "Text for your agent's memory:\n\n%s\n\n", p.Text)
		if got.MemoryDir != "" {
			fmt.Fprintf(out, "Memory folder: %s\n", got.MemoryDir)
		} else {
			fmt.Fprintln(out, "No Claude Code memory folder was found for this project; keep the text in your agent's own memory.")
		}
	case p.Kind == "conflict" && got.Keep == "both":
		var swapped []string // the note sides, in the order of the new ids
		for _, s := range p.Sides {
			if strings.HasPrefix(s.ID, "N-") {
				swapped = append(swapped, s.ID+" replaced by ")
			}
		}
		for i, id := range []string{got.ID, got.Also}[:len(swapped)] {
			swapped[i] += id
		}
		fmt.Fprintf(out, "#%s accepted: each in its case; %s\n", app.DreamLabel(p), strings.Join(swapped, ", "))
		if got.Edit != "" {
			fmt.Fprintln(out, got.Edit)
		}
	case p.Kind == "conflict" && got.Edit != "":
		fmt.Fprintf(out, "#%s accepted: %s holds.\n%s\n", app.DreamLabel(p), got.Keep, got.Edit)
	case p.Kind == "conflict":
		fmt.Fprintf(out, "#%s accepted: %s holds; %s replaced by %s\n", app.DreamLabel(p), got.Keep, got.Lost, got.ID)
	case p.Kind == "instruction":
		fmt.Fprintf(out, "#%s accepted: the line was replaced in %s; nothing was committed. Review the change and commit it yourself.\n\n%s", app.DreamLabel(p), p.Target, got.Diff)
	case p.Kind == "runbook":
		fmt.Fprintf(out, "#%s accepted: created the runbook %s", app.DreamLabel(p), got.ID)
		switch {
		case got.Note != "":
			fmt.Fprintf(out, "; %s shortened into %s", p.Target, got.Note)
		case p.Target != "":
			fmt.Fprintf(out, "; %s left and points at it", p.Target)
		}
		fmt.Fprintln(out)
	case p.Kind == "check":
		fmt.Fprintf(out, "#%s accepted: opened the card %s for the check; %s stays active. See it with 'cerne show %s'.\n", app.DreamLabel(p), got.ID, p.Target, got.ID)
	case p.Kind == "lessons":
		fmt.Fprintf(out, "#%s accepted: the lessons page of %s is in force. Read it with 'cerne show %s'.\n", app.DreamLabel(p), p.Target, got.ID)
	case p.Kind == "trigger":
		fmt.Fprintf(out, "#%s accepted: changed where %s shows up\n", app.DreamLabel(p), got.ID)
	default:
		fmt.Fprintf(out, "#%s accepted: %s %s\n", app.DreamLabel(p), dreamVerb(p.Kind), got.ID)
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
		Use:   "reject <n|pN>",
		Short: "Reject a dream proposal: it closes and nothing changes (a person decides)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, _, err := app.ParseDreamRef(args[0]); err != nil {
				return err
			}
			if err := app.CheckHumanDreamDecision(); err != nil {
				return err
			}
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			p, err := app.RejectDream(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), args[0], reason)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "#%s rejected: nothing was changed.\n", app.DreamLabel(p))
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why it is rejected")
	return cmd
}

func newDreamForgetCmd(dir *string) *cobra.Command {
	var session string
	cmd := &cobra.Command{
		Use:   "forget",
		Short: "Remove this machine's shared session digests from the backend (all, or one with --session)",
		Long: "Removes the digests this machine shared with dream.share_digests from the backend's current state, in one commit: all of them, or one with --session <id>. " +
			"Other machines' digests are never touched. The backend is a git repository, so its history still holds what was removed; cerne does not rewrite it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := resolvePaths(*dir)
			if err != nil {
				return err
			}
			gone, err := app.ForgetDreamDigests(ctx.repoDir, ctx.projDir, filepath.Dir(ctx.repoDir), session)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(gone) == 0 {
				fmt.Fprintln(out, "No shared digests of this machine to remove.")
				return nil
			}
			fmt.Fprintf(out, "Removed %d digest(s) of this machine (%s) from the backend's current state: the next passes on any machine no longer read them.\n", len(gone), app.MachineActor())
			fmt.Fprintln(out, "The backend's git history still holds them; cerne cannot rewrite it.")
			return nil
		},
	}
	cmd.Flags().StringVar(&session, "session", "", "remove only the digest of this session id")
	return cmd
}
