package cli

import (
	"encoding/json"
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
	"github.com/henriquesakata/cerne/internal/store"
)

func newWorkCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "work",
		Short: "Register and manage agent activity (transient work-in-progress) in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newWorkStartCmd(&dir))
	cmd.AddCommand(newWorkHandoffCmd(&dir))
	cmd.AddCommand(newWorkLinkCmd(&dir))
	cmd.AddCommand(newWorkLogCmd(&dir))
	cmd.AddCommand(newWorkDoneCmd(&dir))
	cmd.AddCommand(newWorkAbandonCmd(&dir))
	cmd.AddCommand(newWorkListCmd(&dir))
	cmd.AddCommand(newWorkCurrentCmd(&dir))
	return cmd
}

func newWorkStartCmd(dir *string) *cobra.Command {
	var ref, agent, paths, from, goal string
	var force bool
	cmd := &cobra.Command{
		Use:   "start <description>",
		Short: "Register a new active agent activity (work-in-progress)",
		Long: "Registers a transient activity (not a feature) — investigating an error, reviewing an MR — as " +
			"active in the backend, so another agent (this machine, another, or a teammate) can see it's already " +
			"being worked and not duplicate it. Actor defaults to this machine's pseudonym (m-<8hex>); --agent overrides it. " +
			"--ref links the activity to existing features, decisions, works, notes or runbooks (F-/E-/T-/B-/D-/W-/N-/RB- ids; unknown id aborts, nothing written). " +
			"--paths declares the path globs the activity intends to touch (e.g. internal/server/**); an overlap " +
			"with another active work prints a warning (F-0151) — the conflict check becomes part of registering.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkStart(cmd, *dir, args[0], ref, agent, paths, from, goal, force)
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "take over this active work: inherits its refs, prints its last handoff, takes its pending HO- and closes it as done (handed off)")
	cmd.Flags().StringVar(&ref, "ref", "", "comma-separated F-/E-/T-/B-/D-/W-/N-/RB- ids this activity relates to")
	cmd.Flags().StringVar(&agent, "agent", "", "actor name (defaults to this machine's pseudonym); a value with '@' is recorded as its pseudonym")
	cmd.Flags().StringVar(&goal, "goal", "", goalHelp+"; with --from, the origin's when omitted")
	cmd.Flags().StringVar(&paths, "paths", "", "comma-separated path globs this activity intends to touch")
	// Read by the bind hook from the command line, never here: only the hook knows the session (B-0191).
	cmd.Flags().Bool("earlier-turns", false, "count on this activity the earlier turns of this session that no card or work owns (opened after the turn that did the task)")
	cmd.Flags().BoolVar(&force, "force", false, "bypass the duplicate-registration guard (F-0147) for a consciously distinct problem; with --from, also take over a work without handoff that another session is bound to")
	return cmd
}

// printAdopted says the start handed back the session's own work (F-0642):
// nothing was written, but for a new goal (F-0835).
func printAdopted(out io.Writer, w app.StartedWork, refs, paths []string, newGoal bool) {
	fmt.Fprintf(out, "%s adopted (active) — %s (actor: %s)\n", w.ID, w.Title, w.Actor)
	fmt.Fprintf(out, "%s was opened by this session and was not bound to it; nothing new was created.\n", w.ID)
	if (refs != nil && !slices.Equal(refs, w.Refs)) || (paths != nil && !slices.Equal(paths, w.Paths)) {
		fmt.Fprintf(out, "kept as it is — refs: %s; paths: %s\n", orNone(joinRefs(w.Refs)), orNone(joinRefs(w.Paths)))
	}
	if newGoal {
		fmt.Fprintf(out, "%s: goal %s\n", w.ID, w.Goal)
	}
}

func runWorkStart(cmd *cobra.Command, dir, title, ref, agent, paths, from, goal string, force bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	declared := splitInforms(paths)
	// Path-conflict check (F-0151 crit. 6): computed against the board BEFORE
	// this work lands, so it never matches itself. Warning only — shared files
	// are often legitimate; the title guard (F-0147) is the blocking one.
	overlaps, err := app.FindPathOverlap(ctx.repoDir, declared)
	if err != nil {
		return err
	}
	w, err := app.StartWork(ctx.repoDir, ctx.projDir, title, splitInforms(ref), agent, force, declared, from, goal)
	if err != nil {
		return err
	}
	if w.Adopted {
		printAdopted(cmd.OutOrStdout(), w, splitInforms(ref), declared, goal != "")
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "%s created (active) — %s (actor: %s)\n", w.ID, w.Title, w.Actor)
	}
	if w.Taken.ID != "" { // F-0368 crit. 6: --from took the origin's pending handoff
		fmt.Fprintf(cmd.OutOrStdout(), "took %s — closed %s (handed off to %s via %s)\n", w.Taken.ID, w.From, w.ID, w.Taken.ID)
	} else if from != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "closed %s (handed off to %s)\n", w.From, w.ID)
	}
	if from != "" {
		// The origin is closed: session bindings pointing at it are dead (F-0151 crit. 5).
		if err := app.ClearBindings(filepath.Dir(ctx.repoDir), w.From); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: clearing session bindings: %v\n", err)
		}
	}
	// The planning works this one replaced, the unbound ones it kept, and the
	// ones another session holds — no closing command for those, they may be
	// live (F-0341 crit. 4 and 5).
	for _, id := range w.Superseded {
		fmt.Fprintf(cmd.OutOrStdout(), "closed %s (superseded by %s)\n", id, w.ID)
	}
	for _, id := range w.Kept {
		fmt.Fprintf(cmd.OutOrStdout(), "%s left active (not bound to this session); if it is finished: cerne work done %s\n", id, id)
	}
	for _, id := range w.Held {
		fmt.Fprintf(cmd.OutOrStdout(), "%s left active: another session holds it\n", id)
	}
	// F-0650: a ref that another session holds is a warning, never a refusal —
	// work start --ref is the documented way to resume a card.
	for _, card := range slices.Sorted(maps.Keys(w.Holders)) {
		for _, h := range w.Holders[card] {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s is held by %s — confirm with whoever holds it before going on\n", card, h.Line())
		}
	}
	// F-0339 crit. 6 and 8: what the session before left, read before starting.
	for _, h := range w.Handoffs {
		printHandoff(cmd.OutOrStdout(), h)
	}
	for _, m := range overlaps {
		if m.ID == w.ID {
			continue // the adopted work is not its own conflict (F-0642)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "warning: paths overlap active %s (%s) on %s — coordinate before touching shared files\n",
			m.ID, m.Title, joinRefs(m.Globs))
	}
	printOpened(cmd.OutOrStdout(), ctx, w.Work)
	return nil
}

const goalHelp = "what the person gets when this work is done, in one line of up to 160 characters, without ids (F-0835)"

// printOpened ends the output of a command that opened w: the index of its card
// and, when it drives several with no goal, the line that asks for one.
func printOpened(out io.Writer, ctx projCtx, w store.Work) {
	if t := taskRef(w.Refs); t != "" { // E-0005 criterion 9: the session binds here
		printTaskIndex(out, ctx.projDir, ctx.repoDir, t, w.ID, true, cardsAmong(w.Refs)...)
	}
	printGoalMissing(out, ctx.repoDir, w)
}

// printGoalMissing asks for the goal of a work that drives several cards and
// has none (F-0835): its title is a list of ids. Advice only.
func printGoalMissing(out io.Writer, repoDir string, w store.Work) {
	if app.GoalMissing(w.Refs, w.Goal) {
		fmt.Fprintf(out, "%s drives several cards and has no goal; say what the person gets when it is done, in one line, in %s, with no ids: cerne work link %s --goal \"<goal>\"\n",
			w.ID, store.DocsLanguage(repoDir), w.ID)
	}
}

func newWorkHandoffCmd(dir *string) *cobra.Command {
	var file, next, evidence string
	var ifs []string
	cmd := &cobra.Command{
		Use:   "handoff <id> --next <next step> [--file <brief.md>] [--evidence <ref>,…] [--if \"<condition> → <action>\"]…",
		Short: "Pass the baton: record a handoff (brief, evidence, next step) with its own HO- code",
		Long: "Records a handoff of an active work as an HO- entity in the backend (F-0368): the brief (from --file or " +
			"stdin), the evidence and the next step, in state pending. Pass only the printed HO- code: the receiver runs " +
			"'cerne handoff take HO-…', which opens its own work and closes this one. A newer handoff of the same work " +
			"supersedes the pending one. --evidence lists durable references (path, URL, command, cerne id); a path in a " +
			"temporary folder is refused. --if (repeatable) records one contingency per flag, verbatim.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			brief, err := readOptionalBody(cmd, file)
			if err != nil {
				return err
			}
			ho, err := app.HandoffWork(ctx.repoDir, ctx.projDir, args[0], brief, next, splitInforms(evidence), ifs)
			if err != nil {
				return err
			}
			w := strings.ToUpper(strings.TrimSpace(args[0]))
			fmt.Fprintf(cmd.OutOrStdout(), "cerne: handoff %s (%s) — pass the code; the receiver runs: cerne handoff take %s\n", ho, w, ho)
			if ids, err := app.UncoveredCards(ctx.repoDir, ho); err == nil && len(ids) > 0 { // a warning, never a refusal (F-0678)
				fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s names live cards missing from its refs: %s — add them: cerne handoff link %s --ref %s\n",
					ho, strings.Join(ids, ", "), ho, strings.Join(ids, ","))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "markdown file with the brief (or pipe it on stdin)")
	cmd.Flags().StringVar(&next, "next", "", "the next step (required)")
	cmd.Flags().StringVar(&evidence, "evidence", "", "comma-separated durable references (path, URL, command, cerne id)")
	cmd.Flags().StringArrayVar(&ifs, "if", nil, `a contingency "<condition> → <action>", kept verbatim (repeatable)`)
	return cmd
}

func newWorkDoneCmd(dir *string) *cobra.Command {
	var note string
	cmd := &cobra.Command{
		Use:   "done <id>",
		Short: "Close an active activity as done",
		Long:  "Moves an active work to done (terminal) — the record stays as queryable history. --note captures the outcome.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkFinish(cmd, *dir, args[0], note, false, "")
		},
	}
	cmd.Flags().StringVar(&note, "note", "", "closing note (the outcome)")
	return cmd
}

func newWorkAbandonCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "abandon <id>",
		Short: "Close an active activity as abandoned (--reason required)",
		Long:  "Moves an active work to abandoned (terminal) — the record stays as queryable history. --reason is required.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkFinish(cmd, *dir, args[0], "", true, reason)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why the activity was abandoned (required)")
	return cmd
}

func runWorkFinish(cmd *cobra.Command, dir, id, note string, abandon bool, reason string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	out, err := app.FinishWork(ctx.repoDir, ctx.projDir, id, note, abandon, reason)
	if err != nil {
		return err
	}
	// Session bindings pointing at a closed work are dead (F-0151 crit. 5);
	// best-effort — CurrentBinding self-heals stale files anyway.
	if err := app.ClearBindings(filepath.Dir(ctx.repoDir), out.ID); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: clearing session bindings: %v\n", err)
	}
	if out.AlreadyDone {
		msg := fmt.Sprintf("%s was already done; nothing changed", out.ID)
		if strings.TrimSpace(note) != "" {
			msg += " (the note was not recorded)"
		}
		fmt.Fprintln(cmd.OutOrStdout(), msg)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s -> %s\n", out.ID, out.From, out.To)
	if out.CostLine != "" {
		fmt.Fprintln(cmd.OutOrStdout(), out.CostLine)
	}
	if out.Warning != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), out.Warning) // F-0635
	}
	return nil
}

func newWorkCurrentCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "current <session-id>",
		Short: "Show the live work/feature bound to a Claude Code session (F-0151)",
		Long: "Resolves the session binding written by the work-bind hook: the W-/F- id the session registered " +
			"via 'cerne work start'/'cerne feature start'. A binding whose entity is no longer live (done, " +
			"abandoned, implemented) reads as absent. Local-only — never touches the network.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkCurrent(cmd, *dir, args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func runWorkCurrent(cmd *cobra.Command, dir, sess string, asJSON bool) error {
	ctx, err := resolvePaths(dir) // no origin pull: the gate path must stay fast and offline
	if err != nil {
		return err
	}
	id, bound, err := app.CurrentBinding(filepath.Dir(ctx.repoDir), ctx.repoDir, sess, "")
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Session string `json:"session"`
			Bound   bool   `json:"bound"`
			ID      string `json:"id,omitempty"`
		}{sess, bound, id})
	}
	if bound {
		fmt.Fprintf(w, "%s -> %s\n", sess, id)
	} else {
		fmt.Fprintf(w, "no live binding for session %s\n", sess)
	}
	return nil
}

func newWorkListCmd(dir *string) *cobra.Command {
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List agent activity — active by default; --all includes recently terminated",
		Long: "Lists work read straight from the backend store — the 'is someone already on this?' check before " +
			"opening another agent. Active by default; --all also shows done/abandoned. --json for machine output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkList(cmd, *dir, all, asJSON)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include terminated (done/abandoned) activity")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func runWorkList(cmd *cobra.Command, dir string, all, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	return writeWorkList(cmd.OutOrStdout(), ctx.repoDir, all, asJSON)
}

// writeWorkList is 'work list' over the clone as it is: no remote is asked.
func writeWorkList(w io.Writer, repoDir string, all, asJSON bool) error {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return err
	}
	shown := make([]store.Work, 0, len(works))
	for _, wk := range works {
		if !all && wk.State != domain.WorkActive {
			continue
		}
		shown = append(shown, wk)
	}

	// F-0361: read-only view of the per-machine session bindings.
	sessionsByWork := app.WorkSessions(shown, app.SessionSignals(filepath.Dir(repoDir)))

	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		type sessionJSON struct {
			Session    string    `json:"session"`
			Agent      string    `json:"agent,omitempty"` // a subagent's binding (F-0376)
			LastSignal time.Time `json:"last_signal"`
		}
		var sessions map[string][]sessionJSON
		for id, l := range sessionsByWork {
			if sessions == nil {
				sessions = map[string][]sessionJSON{}
			}
			for _, s := range l {
				sessions[id] = append(sessions[id], sessionJSON{s.Session, s.Agent, s.LastSignal})
			}
		}
		return enc.Encode(struct {
			Works    []store.Work             `json:"works"`
			Sessions map[string][]sessionJSON `json:"sessions,omitempty"`
		}{shown, sessions})
	}

	now := time.Now().UTC()
	localActor := app.MachineActor()
	for _, wk := range shown {
		fmt.Fprintln(w, workLine(wk, sessionsByWork[wk.ID], localActor, now))
	}
	if len(shown) == 0 {
		if all {
			fmt.Fprintln(w, "No activity registered. Use 'cerne work start \"<description>\"' to register one.")
		} else {
			fmt.Fprintln(w, "No active activity. Use 'cerne work start \"<description>\"' to register one, or 'cerne work list --all' for history.")
		}
	}
	return nil
}

// workLine is one line of 'work list'.
func workLine(wk store.Work, sigs []app.SessionSignal, localActor string, now time.Time) string {
	line := fmt.Sprintf("%s  [%s]  %s  actor: %s  age: %s", wk.ID, wk.State, wk.Title, wk.Actor, formatAge(now.Sub(wk.UpdatedAt)))
	if len(wk.Refs) > 0 {
		line += "  refs: " + joinRefs(wk.Refs)
	}
	if wk.Goal != "" {
		line += "  goal: " + wk.Goal
	}
	if wk.State == domain.WorkActive {
		line += "  " + sessionText(sigs, wk.Actor, localActor, now)
	}
	return line
}

// sessionText is the "session:" column of a work list line (F-0361).
func sessionText(sigs []app.SessionSignal, actor, localActor string, now time.Time) string {
	if len(sigs) > 0 {
		parts := make([]string, len(sigs))
		for i, s := range sigs {
			id := short8(s.Session)
			if s.Agent != "" { // F-0376: a subagent's own binding
				id += " agent " + short8(s.Agent)
			}
			parts[i] = fmt.Sprintf("%s signal %s ago", id, formatAge(now.Sub(s.LastSignal)))
		}
		return "session: " + strings.Join(parts, ", ")
	}
	// F-0442: the author is a machine pseudonym; one that is not this machine's
	// is another machine or another user on it.
	if p := strings.TrimPrefix(actor, "agent:"); strings.HasPrefix(p, "m-") && p != localActor {
		return "session: on another machine or user (" + p + ")"
	}
	return "session: none on this machine"
}

// short8 is the first 8 bytes of a session or agent id, as the list shows them.
func short8(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// formatAge renders a duration compactly (e.g. "3h", "2d") for the list table.
func formatAge(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func joinRefs(refs []string) string {
	out := ""
	for i, r := range refs {
		if i > 0 {
			out += ","
		}
		out += r
	}
	return out
}

func newWorkLogCmd(dir *string) *cobra.Command {
	var file, actor string
	var corrects int
	cmd := &cobra.Command{
		Use:   "log <id> [\"<text>\"] [--file <f>] [--actor owner|<nickname>] [--corrects <n>]",
		Short: "Record one decision on an active work (append-only, with time and author)",
		Long: "Appends one entry to the work's log (F-0397): the literal text (argument, --file or stdin), the UTC time, " +
			"the actor and who recorded it. --actor owner marks the owner's word, --actor <nickname> a nickname; the " +
			"default is this session's identity. recorded_by always holds this session's identity, so 'the owner said' " +
			"written by an agent is never mistaken for the owner writing. An entry is never edited or deleted: correct " +
			"one with a new entry, --corrects <n>. An e-mail or person id in the text or the actor is refused.\n\n" +
			"The entry is queued: the command answers once the request is stored, without a number, and a background " +
			"process writes it ('cerne queue'). --wait, CI and --corrects write before answering.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			text, err := "", error(nil)
			if len(args) == 2 {
				text = args[1]
			} else if text, err = readOptionalBody(cmd, file); err != nil {
				return err
			}
			var refusal error
			if corrects == 0 {
				var done bool
				done, refusal = queueWrite(cmd, *dir, "work log on "+domain.CanonicalID(args[0]), func(ctx projCtx) string {
					return app.WaitingWorkLog(ctx.repoDir, args[0], actor, text)
				}, func(ctx projCtx) (string, error) {
					return app.EnqueueWorkLog(ctx.repoDir, ctx.projDir, args[0], actor, text, time.Now())
				})
				if done {
					return refusal
				}
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			e, err := app.AppendWorkLog(ctx.repoDir, ctx.projDir, args[0], actor, text, corrects, time.Now())
			if err != nil {
				return refusedOr(refusal, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "logged #%d on %s at %s\n", e.Seq, strings.ToUpper(strings.TrimSpace(args[0])), app.LogTime(e.UTC))
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "file with the text (or pipe it on stdin)")
	cmd.Flags().StringVar(&actor, "actor", "", "who the decision came from: owner or a nickname (default: this session)")
	cmd.Flags().IntVar(&corrects, "corrects", 0, "the entry number this one corrects")
	cmd.Flags().Bool("wait", false, waitHelp)
	return cmd
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func newWorkLinkCmd(dir *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "link <W-id> [--ref <ids>] [--unlink <ids>] [--goal <goal>]",
		Short: "Add or remove refs on an active work (and on its pending handoff), or set its goal",
		Long: "Changes the refs of an active work and, when it has one, of its pending handoff, in one commit (F-0678): " +
			"the board follows the work's refs. --ref ids are validated like 'work start --ref'; an id in both lists is " +
			"refused; a work that is not active is refused. --goal sets or replaces what the person gets when the work is " +
			"done, which the Activity screen shows as its title; --goal \"\" clears it. Nothing to change writes nothing.",
		Args: cobra.ExactArgs(1),
	}
	add, remove := linkFlags(cmd)
	goal := cmd.Flags().String("goal", "", goalHelp+"; \"\" clears it")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		var goals []string
		if cmd.Flags().Changed("goal") {
			goals = []string{*goal}
		} else if err := requireLinkFlags(*add, *remove); err != nil {
			return fmt.Errorf("%w and/or --goal <goal>", err)
		}
		ctx, err := resolveProject(*dir)
		if err != nil {
			return err
		}
		r, err := app.LinkWorkRefs(ctx.repoDir, ctx.projDir, args[0], "", splitInforms(*add), splitInforms(*remove), goals...)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if len(r.Added)+len(r.Removed) > 0 || !r.GoalChanged {
			printRefsChanged(out, r)
		}
		w, err := store.LoadWork(ctx.repoDir, r.Work)
		if err != nil {
			return err
		}
		switch {
		case r.GoalChanged && w.Goal == "":
			fmt.Fprintf(out, "%s: goal cleared\n", w.ID)
		case r.GoalChanged:
			fmt.Fprintf(out, "%s: goal %s\n", w.ID, w.Goal)
		}
		printGoalMissing(out, ctx.repoDir, w)
		return nil
	}
	return cmd
}
