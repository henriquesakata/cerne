package cli

import (
	"cmp"
	"context"
	"encoding/json"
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
	"github.com/henriquesakata/cerne/internal/verbs"
)

func newNoteCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "note",
		Short: "Create and manage notes (durable team knowledge) in the backend",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(newNoteNewCmd(&dir))
	cmd.AddCommand(verbs.MarkChat(newNoteListCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteTagsCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteShowCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteRetagCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteWhenCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteForbidCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteLinkCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newNoteGistCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newQuestionsCmd(&dir, "note", "N")))
	cmd.AddCommand(verbs.MarkChat(newNoteKeepCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newNoteHarvestCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newNoteFeedbackCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newNoteCheckCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newNoteAboutCmd(&dir)))
	cmd.AddCommand(newNoteRetireCmd(&dir))
	cmd.AddCommand(verbs.MarkChat(newNoteCandidateCmd(&dir)))
	cmd.AddCommand(verbs.MarkLocal(newNotePromoteCmd(&dir)))
	cmd.AddCommand(newNoteSupersedeCmd(&dir), legacyName(newNoteSupersedeCmd(&dir), "substituir"))
	cmd.AddCommand(verbs.MarkChat(newNoteMergeCmd(&dir)))
	cmd.AddCommand(verbs.MarkChat(newErrataCmd(&dir)))
	return cmd
}

// writeNoteDeliveries writes what this machine's logs say of where the note
// went, for 'note show'.
func writeNoteDeliveries(w io.Writer, cache, id string, when []string) {
	d := app.NoteDeliveries(cache)[id]
	measured := !app.NoteUseSince(cache).IsZero()
	fmt.Fprintf(w, "deliveries: %d\n", d.Count)
	if d.Count > 0 {
		fmt.Fprintf(w, "last delivery: %s\n", d.Last.UTC().Format(time.RFC3339))
		var parts []string
		for _, ch := range deliveryChannels {
			if c := d.ByChannel[ch]; c > 0 {
				part := fmt.Sprintf("%s %d", channelLabel(ch), c)
				if measured {
					part += fmt.Sprintf(" (used %d)", d.UsedByChannel[ch])
				}
				parts = append(parts, part)
			}
		}
		fmt.Fprintf(w, "by channel: %s\n", strings.Join(parts, " · "))
		if measured {
			fmt.Fprintf(w, "used after delivery: %d of %d\n", d.Used, d.Count)
		}
		fmt.Fprintln(w, "recent deliveries:")
		for _, r := range app.RecentNoteDeliveries(cache, id, when) {
			fmt.Fprintf(w, "  %s  %s", r.TS.UTC().Format(time.RFC3339), channelLabel(r.Channel))
			if r.Target != "" {
				fmt.Fprintf(w, "  %s", r.Target)
			}
			fmt.Fprintln(w)
		}
	}
	if measured {
		fmt.Fprintf(w, "spontaneous reads: %d\n", d.Spontaneous)
	}
	if c := app.CriticDeliveries(cache)[id]; c > 0 {
		fmt.Fprintf(w, "sent to the critic: %d time(s)\n", c)
	}
}

// deliveryFields are the delivery log's two numbers in a note's JSON (F-0572).
type deliveryFields struct {
	Deliveries   int        `json:"deliveries"`
	LastDelivery *time.Time `json:"last_delivery,omitempty"`
	// The use of the deliveries (F-0692): absent until the log holds a use
	// line, because before it nothing says a delivery went unused.
	Used          *int           `json:"used,omitempty"`
	UsedByChannel map[string]int `json:"used_by_channel,omitempty"`
	Spontaneous   *int           `json:"spontaneous_reads,omitempty"`
}

var deliveryChannels = []string{app.DeliveryEdit, app.DeliveryBash, app.DeliveryReminder, app.DeliveryContext}

// channelLabel is a delivery channel as the owner reads it (F-0577).
func channelLabel(ch string) string {
	switch ch {
	case app.DeliveryEdit:
		return "edit"
	case app.DeliveryBash:
		return "command"
	case app.DeliveryReminder:
		return "prompt reminder"
	case app.DeliveryContext:
		return "context pack"
	}
	return ch
}

// deliveryJSON is d as JSON; measured is whether the log has a use line.
func deliveryJSON(d app.DeliveryStat, measured bool) deliveryFields {
	f := deliveryFields{Deliveries: d.Count}
	if measured {
		f.Used, f.UsedByChannel, f.Spontaneous = &d.Used, d.UsedByChannel, &d.Spontaneous
	}
	if d.Count > 0 {
		last := d.Last.UTC()
		f.LastDelivery = &last
	}
	return f
}

func newNoteListCmd(dir *string) *cobra.Command {
	var all, asJSON, unreviewed, covered, candidate bool
	var facet, component, onPath, when string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List notes (durable knowledge) — active by default; --all includes history",
		Long: "Lists notes read straight from the backend (store), not from the '.docs/' projection — so it sees the " +
			"knowledge even when '.docs/' is stale (no 'cerne pull'). By default shows only the " +
			"active ones; --all includes the superseded (history). Each line carries id, state, title and markers " +
			"(durable, informs F-/E-/T-/B-/D-/RB-/N-/I-, facet/component, successor). Filter by --facet and/or --component (logical AND). " +
			"--component takes a group (a,b,c): the notes with any of them, most matches first and, on a tie, the rarest matched component first; each line adds the gist and what matched. " +
			"--path <file> lists the active notes that cite that file (full path, then dir suffix, then a unique bare name; newest first), the same rule as the edit hook, without its cap of 3. " +
			"--when <condition> lists the notes that hold then (F-0748): always, subject, about, edit or bash (any of the kind), edit:<path> for a file, or 'bash:<command>' for what a command brings, without the hook's cap of 3. " +
			"--unreviewed lists only the notes an agent wrote that no person has kept yet (they carry 'not reviewed' in every listing). " +
			"--covered lists only the notes whose rule a check enforces before the push, checked by another agent ('cerne note check'): the package, the hooks and the prompt do not push them. " +
			"When a note has a mark that does not count yet, a second part lists it with the file and why: CI only, nobody checked, a common mistake went through, or the file or the note changed since the check (not with --json). " +
			"--json for structured output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteList(cmd, *dir, all, asJSON, unreviewed, covered, candidate, facet, component, onPath, when)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include superseded notes (history)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.Flags().BoolVar(&unreviewed, "unreviewed", false, "only the notes an agent wrote that no person has kept")
	cmd.Flags().BoolVar(&covered, "covered", false, "only the notes a check enforces before the push, then the marked ones that do not count yet and why")
	cmd.Flags().BoolVar(&candidate, "candidate", false, "only the notes marked as candidates for a linked base")
	cmd.Flags().StringVar(&facet, "facet", "", "filter by facet (e.g. infra)")
	cmd.Flags().StringVar(&component, "component", "", "filter by components, any of them (CSV, e.g. gitea,kpack)")
	cmd.Flags().StringVar(&when, "when", "", "only the notes that hold then: always, subject, about, edit, bash, edit:<path> or 'bash:<command>'")
	cmd.Flags().StringVar(&onPath, "path", "", "only the active notes that cite this file (repo-relative or absolute)")
	return cmd
}

// notesCitingPath orders notes (already filtered) by how specifically they cite
// file, dropping the ones that do not; shared rule with the work-gate hook.
func notesCitingPath(ctx projCtx, notes []store.Note, file string) ([]store.Note, error) {
	rel := filepath.ToSlash(file)
	if filepath.IsAbs(file) {
		r, err := filepath.Rel(ctx.projDir, file)
		if err != nil {
			return nil, err
		}
		rel = filepath.ToSlash(r)
	}
	cacheDir := filepath.Dir(ctx.repoDir)
	found, err := app.NotesForPath(context.Background(), cacheDir, ctx.repoDir, rel, app.UniqueNames(context.Background(), ctx.projDir))
	if err != nil {
		return nil, err
	}
	byID := map[string]store.Note{}
	for _, n := range notes {
		byID[n.ID] = n
	}
	var out []store.Note
	for _, f := range found {
		if n, ok := byID[f.ID]; ok {
			out = append(out, n)
		}
	}
	return out, nil
}

// holdsWhen is the filter of 'note list --when': whether a condition of a note
// is of the kind, or fires on the file or the command, that when names.
func holdsWhen(when string) (func(trig string) bool, error) {
	when = strings.TrimSpace(when)
	kind, arg, _ := strings.Cut(when, ":")
	switch {
	case when == "" || when == domain.TriggerAlways || when == domain.TriggerSubject:
		return func(t string) bool { return t == when }, nil
	case when == "edit" || when == "bash" || when == "about":
		return func(t string) bool { return strings.HasPrefix(t, kind+":") }, nil
	case kind == "edit" && arg != "":
		return func(t string) bool { return domain.PathTriggerScore(t, arg) > 0 }, nil
	case kind == "bash" && arg != "":
		return func(t string) bool { return domain.CommandTriggerWords(t, arg) > 0 }, nil
	}
	return nil, fmt.Errorf("--when %q is no condition: use always, subject, about, edit, bash, edit:<path> or 'bash:<command>'", when)
}

func runNoteList(cmd *cobra.Command, dir string, all, asJSON, onlyUnreviewed, onlyCovered, onlyCandidates bool, facet, component, onPath, when string) error {
	holds, err := holdsWhen(when)
	if err != nil {
		return err
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notes, err := store.LoadAllNotes(ctx.repoDir)
	if err != nil {
		return err
	}
	// Normalize the filters to the stored form so '--facet Infra'/'--component
	// Gitea' match the lower/slug values persisted on the note.
	facetQ := strings.ToLower(strings.TrimSpace(facet))
	compQ := domain.NormalizeComponents(splitInforms(component))
	w := cmd.OutOrStdout()
	shown := make([]store.Note, 0, len(notes))
	for _, n := range notes {
		if !all && n.State != domain.NoteActive {
			continue
		}
		if facetQ != "" && !slices.Contains(n.Facets, facetQ) {
			continue
		}
		if when != "" && !slices.ContainsFunc(n.When, holds) {
			continue
		}
		if onlyCandidates && n.CandidateFor == nil {
			continue
		}
		if onlyUnreviewed && !app.NoteUnreviewed(ctx.repoDir, n) {
			continue
		}
		shown = append(shown, n)
	}
	if onPath != "" {
		if shown, err = notesCitingPath(ctx, shown, onPath); err != nil {
			return err
		}
	}
	// Each part of --covered is ranked on its own, and the group ranks last, so
	// with --path its order is the final one.
	var uncounted []store.Note
	if onlyCovered {
		shown, uncounted = splitCovered(ctx, shown)
	}
	shown, matched := rankNotes(shown, compQ)
	uncounted, _ = rankNotes(uncounted, compQ)

	delivered := app.NoteDeliveries(filepath.Dir(ctx.repoDir)) // F-0572
	measured := !app.NoteUseSince(filepath.Dir(ctx.repoDir)).IsZero()
	marks := enforceMarks(ctx) // F-0754
	if asJSON {
		return writeNoteListJSON(w, ctx, shown, matched, delivered, measured, marks)
	}

	for _, n := range shown {
		line := fmt.Sprintf("%s  [%s]  %s", n.ID, n.State, n.Title)
		// A glossary list reads as the glossary: term — definition (F-0550).
		if n.Gist != "" && (matched != nil || slices.Contains(n.Components, domain.GlossaryComponent)) {
			line += " — " + n.Gist
		}
		var tags []string
		// The reserved component 'convention' marks a prescriptive convention
		// (F-0165): surface it first so an agent tells guidance from discovery.
		if slices.Contains(n.Components, domain.ConventionComponent) {
			tags = append(tags, "convention")
		}
		if n.Durable {
			tags = append(tags, "durable")
		}
		if app.NoteUnreviewed(ctx.repoDir, n) {
			tags = append(tags, "not reviewed") // F-0622
		}
		for _, e := range app.Enforcements(ctx.repoDir, ctx.projDir, n.ID, marks) {
			tags = append(tags, "enforced by "+enforceLine(e))
		}
		if len(n.Facets) > 0 {
			tags = append(tags, "facet "+strings.Join(n.Facets, ","))
		}
		if len(n.Components) > 0 {
			tags = append(tags, "comp "+strings.Join(n.Components, ","))
		}
		if len(n.Informs) > 0 {
			tags = append(tags, "informs "+strings.Join(n.Informs, ","))
		}
		if n.SupersededBy != "" {
			tags = append(tags, "→ "+n.SupersededBy)
		}
		tags = append(tags, promoteTags(ctx.projDir, n)...)
		if m := matched[n.ID]; m != nil {
			tags = append(tags, "matched "+strings.Join(m, ","))
		}
		d := delivered[n.ID]
		tags = append(tags, fmt.Sprintf("deliveries %d", d.Count))
		if d.Count > 0 {
			tags[len(tags)-1] += " · last " + d.Last.UTC().Format(time.RFC3339)
		}
		if len(tags) > 0 {
			line += "  · " + strings.Join(tags, " · ")
		}
		fmt.Fprintln(w, line)
	}
	if len(shown) == 0 {
		fmt.Fprintln(w, emptyNoteList(onPath, onlyCandidates, onlyCovered, all))
	}
	writeUncounted(w, ctx, uncounted, marks)
	return nil
}

func writeNoteListJSON(w io.Writer, ctx projCtx, shown []store.Note, matched map[string][]string, delivered map[string]app.DeliveryStat, measured bool, marks []lint.EnforceMark) error {
	type listed struct {
		store.Note
		deliveryFields
		Unreviewed bool              `json:"unreviewed,omitempty"`  // F-0622
		EnforcedBy []app.Enforcement `json:"enforced_by,omitempty"` // F-0754
	}
	out := make([]listed, len(shown))
	for i, n := range shown {
		out[i] = listed{n, deliveryJSON(delivered[n.ID], measured), app.NoteUnreviewed(ctx.repoDir, n), app.Enforcements(ctx.repoDir, ctx.projDir, n.ID, marks)}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(struct {
		Notes   []listed            `json:"notes"`
		Matched map[string][]string `json:"matched,omitempty"`
	}{out, matched})
}

// rankNotes is 'note list --component': the notes with any component of q, best
// first; all of them, as they came, without q.
func rankNotes(notes []store.Note, q []string) ([]store.Note, map[string][]string) {
	if len(q) == 0 {
		return notes, nil
	}
	return rankByComponents(notes, func(n store.Note) (string, []string) { return n.ID, n.Components }, q)
}

// splitCovered separates the notes a check enforces from the rest (F-0754).
func splitCovered(ctx projCtx, notes []store.Note) (covered, rest []store.Note) {
	is := app.CoveredNotes(filepath.Dir(ctx.repoDir), ctx.repoDir, ctx.projDir, nil, true)
	for _, n := range notes {
		if is[n.ID] {
			covered = append(covered, n)
		} else {
			rest = append(rest, n)
		}
	}
	return covered, rest
}

// writeUncounted is the second part of 'note list --covered' (F-0818): the
// active notes that carry a mark and still arrive as text, each with the file
// and why it does not count. A mark that fails before the push hides the CI
// ones of the same note. Silent without any.
func writeUncounted(w io.Writer, ctx projCtx, notes []store.Note, marks []lint.EnforceMark) {
	heading := "\nMarked, but still delivered as text:\n"
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		on := app.Enforcements(ctx.repoDir, ctx.projDir, n.ID, marks)
		if early := slices.DeleteFunc(slices.Clone(on), func(e app.Enforcement) bool { return e.CI }); len(early) > 0 {
			on = early
		}
		var why []string
		for _, e := range on {
			why = append(why, enforceLine(e))
		}
		if why != nil {
			fmt.Fprintf(w, "%s%s  %s\n", heading, n.ID, strings.Join(why, "; "))
			heading = ""
		}
	}
}

// emptyNoteList is what an empty 'note list' says, by the filter asked.
func emptyNoteList(onPath string, onlyCandidates, onlyCovered, all bool) string {
	switch {
	case onPath != "":
		return fmt.Sprintf("No active notes cite %s (the index is rebuilt by 'cerne pull').", onPath)
	case onlyCandidates:
		return "No note waits to be promoted: mark one with 'cerne note candidate <id> --for <base>'."
	case onlyCovered:
		return "No note is covered: a check carries 'cerne:enforces N-NNNN' and another agent tried to break it ('cerne note check N-NNNN')."
	case all:
		return "No notes registered. Use 'cerne note new \"<title>\"' to register durable knowledge."
	}
	return "No active notes. Use 'cerne note new \"<title>\"' to register one, or 'cerne note list --all' to see history."
}

func newNoteTagsCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "tags",
		Short: "Show the tag catalog of active notes (each facet/component with counts)",
		Long: "Aggregates the tags across ACTIVE notes: each distinct facet and component with the count of notes " +
			"carrying it. This is the topic menu — read it first, then pull only the relevant knowledge with " +
			"'cerne note list --facet <f>' / '--component <c>'. Superseded notes are history and not counted. " +
			"--json for structured output.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteTags(cmd, *dir, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func runNoteTags(cmd *cobra.Command, dir string, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	cat, err := app.NoteTagCatalog(ctx.repoDir)
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(cat)
	}
	if len(cat.Facets) == 0 && len(cat.Components) == 0 {
		fmt.Fprintln(w, "No tags in use. Tag notes with 'cerne note new --facet/--component' (or 'cerne note retag').")
		return nil
	}
	printAxis := func(title string, counts map[string]int) {
		if len(counts) == 0 {
			return
		}
		fmt.Fprintln(w, title+":")
		keys := make([]string, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			fmt.Fprintf(w, "  %s (%d)\n", k, counts[k])
		}
	}
	printAxis("Facets", cat.Facets)
	printAxis("Components", cat.Components)
	fmt.Fprintln(w, "Pull a topic with 'cerne note list --facet <f>' or 'cerne note list --component <c>'.")
	return nil
}

func newNoteShowCmd(dir *string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <id>...",
		Short: "Show a note (metadata + body) read straight from the backend",
		Long: "Prints the metadata (id, state, durable, informs, reason/successor) and the note's markdown body, " +
			"both read straight from the backend (store) — immune to a stale '.docs/' projection. The score line is the average " +
			"of the delivered cards' ratings and the adjustments no card changes: a rule, nobody cites it (F-0819). --json prints the " +
			"note's fields (forbid included) plus its body. Several ids print in the order asked, each as it " +
			"would alone; one that fails does not stop the others, and with --json more than one is an array.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return readEach(cmd, args, []string{""}, asJSON, func(id, _ string) error {
				if len(args) > 1 { // the root gate left a base's id to fail alone
					if err := refuseBaseWrite(cmd, []string{id}); err != nil {
						return err
					}
				}
				return runNoteShow(cmd, *dir, id, asJSON)
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func runNoteShow(cmd *cobra.Command, dir, id string, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	n, err := store.LoadNote(ctx.repoDir, id)
	if err != nil {
		return fmt.Errorf("note %s: %w", id, err)
	}
	recordNoteUse(cmd, ctx.repoDir, id)
	feedback, err := app.NoteFeedback(ctx.repoDir, id)
	if err != nil { // the note is the point: an unreadable event log only hides its counts
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: note feedback left out: %v\n", err)
	}
	w := cmd.OutOrStdout()
	standing := app.NoteStandingOf(ctx.repoDir, n)
	if asJSON {
		return writeNoteJSON(w, ctx.repoDir, n, feedback, standing)
	}
	fmt.Fprintf(w, "%s  [%s]  %s\n", n.ID, n.State, n.Title)
	if n.Durable {
		fmt.Fprintln(w, "durable: yes")
	}
	if len(n.Facets) > 0 {
		fmt.Fprintf(w, "facets: %s\n", strings.Join(n.Facets, ", "))
	}
	if len(n.Components) > 0 {
		fmt.Fprintf(w, "components: %s\n", strings.Join(n.Components, ", "))
	}
	if len(n.Informs) > 0 {
		fmt.Fprintf(w, "informs: %s\n", strings.Join(n.Informs, ", "))
	}
	if len(n.When) > 0 {
		fmt.Fprintf(w, "when: %s\n", strings.Join(n.When, ", "))
	}
	if len(n.Forbid) > 0 {
		fmt.Fprintf(w, "forbid: %s\n", strings.Join(n.Forbid, ", "))
	}
	if n.Gist != "" {
		fmt.Fprintf(w, "gist: %s\n", n.Gist)
	}
	printQuestions(w, n.Questions)
	writeEnforcements(w, app.Enforcements(ctx.repoDir, ctx.projDir, id, enforceMarks(ctx)))
	cache := filepath.Dir(ctx.repoDir)
	writeNoteDeliveries(w, cache, id, n.When)
	for _, f := range feedback {
		fmt.Fprintf(w, "feedback on %s: helped on %d card(s)%s, noise on %d\n", f.Context, f.Helped, app.WithStar(f.Starred), f.Noise)
	}
	writeStanding(w, standing)
	writeSuccession(w, n.SupersededBy, n.Reason)
	printPromoteRefs(w, ctx.projDir, n)
	body, err := store.LoadNoteContent(ctx.repoDir, id)
	if err != nil {
		return fmt.Errorf("note %s body: %w", id, err)
	}
	fmt.Fprintf(w, "\n%s\n", strings.TrimRight(body, "\n"))
	// B-0012: the same errata block the generic show prints.
	er, err := store.LoadErrata(ctx.repoDir, id)
	if err != nil {
		return fmt.Errorf("note %s errata: %w", id, err)
	}
	if eb := strings.TrimSpace(string(stripLeadingFrontmatter([]byte(er)))); eb != "" {
		fmt.Fprintf(w, "\n## errata\n%s\n", eb)
	}
	return nil
}

func writeNoteJSON(w io.Writer, repoDir string, n store.Note, feedback []app.ContextFeedback, standing app.NoteStanding) error {
	body, err := store.LoadNoteContent(repoDir, n.ID)
	if err != nil {
		return fmt.Errorf("note %s body: %w", n.ID, err)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	cache := filepath.Dir(repoDir)
	d := app.NoteDeliveries(cache)[n.ID]
	measured := !app.NoteUseSince(cache).IsZero()
	return enc.Encode(struct {
		store.Note
		deliveryFields
		ByChannel map[string]int        `json:"by_channel,omitempty"`
		Recent    []app.RecentDelivery  `json:"recent_deliveries,omitempty"`
		Feedback  []app.ContextFeedback `json:"feedback,omitempty"`
		Critic    int                   `json:"critic_deliveries,omitempty"`  // F-0780
		Rejected  []string              `json:"rejected_by,omitempty"`        // F-0815
		Score     *app.NoteScore        `json:"score,omitempty"`              // F-0819
		Noise     *app.NoiseTiming      `json:"noise_since_change,omitempty"` // F-0825
		Body      string                `json:"body"`
	}{n, deliveryJSON(d, measured), d.ByChannel, app.RecentNoteDeliveries(cache, n.ID, n.When), feedback, app.CriticDeliveries(cache)[n.ID], standing.RejectedBy, standing.Score, standing.Noise, body})
}

// writeStanding says the note's average with the adjustments no card changes,
// and, when it is not pushed at its file or command, who rejects it and what
// brings it back (F-0819).
func writeStanding(w io.Writer, s app.NoteStanding) {
	if n := s.Score; n != nil {
		var adjusts []string
		if n.Rule {
			adjusts = append(adjusts, "+0.5 a rule")
		}
		if n.Uncited {
			adjusts = append(adjusts, "-0.5 nobody cites it")
		}
		fmt.Fprintf(w, "score: average %.2f from %d rating(s), the starting 3.5 weighing as 2; for every card: %s\n",
			n.Average, n.Ratings, cmp.Or(strings.Join(adjusts, ", "), "no adjustment"))
	} else {
		fmt.Fprintln(w, "score: not measured (the answers cannot be read)")
	}
	if t := s.Noise; t != nil {
		fmt.Fprintf(w, "noise since its last change: %d at its moment, %d before it (before its moment it counts only in the score)\n", t.AtMoment, t.Before)
	}
	if len(s.RejectedBy) > 0 {
		fmt.Fprintf(w, "rejected: not pushed at its file or command — %s called it noise and no delivered card was helped. "+
			"One card answering that it helped, or a change to its text, title, gist, conditions or components, frees it there; "+
			"elsewhere it needs a score above 3.5 (cerne guide \"why did this note reach the agent, or not?\").\n", strings.Join(s.RejectedBy, ", "))
	}
}

func newNoteNewCmd(dir *string) *cobra.Command {
	var informs, file, facet, component, gist, forbid, fromIdea, candidateFor string
	var when, questions []string
	var force bool
	cmd := &cobra.Command{
		Use:   "new [title]",
		Short: "Register durable team knowledge as a note (active)",
		Long: "Registers durable project knowledge (gotchas, invariants, tacit conventions) as an active " +
			"note. The body is free text, from --file or standard input (when piped); without a body the note " +
			"is born as a stub for you to fill in. Use --informs to link the note to the entities (F-/E-/T-/B-/D-/RB-/N-/I-) it " +
			"informs. Use --facet (closed axis: infra,code,data,process,auth) and --component (subsystem/tool, " +
			"e.g. gitea,kpack) to organize — both multi-valued, comma-separated. " +
			"Use --when (repeatable) to declare when the note shows up to an agent: edit:<path> (an exact repo-relative path or <dir>/**) " +
			"when it edits a matching file, bash:<words> (e.g. bash:git tag) when it runs a matching shell command (F-0457); or say it holds always (a rule of every card, only a person gives it) or only for who looks for its subject (subject, with no other condition) (F-0748); about:<word>[,<synonym>…] restricts it to the cards that deal with one of the words (F-0816, see 'cerne note when --help'). " +
			"Use --gist for the one line (at most 160 runes) the agent needs when the note shows up: what to do or avoid, not the subject — the hook blocks print it under the note's line (F-0459). " +
			"Use --question (repeatable, at most 5) for the questions the note answers, in the words of who does not know it yet, in any language: the search finds the note by them (F-0742). " +
			"A glossary term (--component glossary) takes its definition in --gist and the words the project does not use for it in --forbid (comma-separated, at least 4 characters each; F-0550). " +
			"A live note with a similar title refuses the creation (F-0324); --force overrides it. " +
			"Personal/machine knowledge (paths, preferences) does NOT go here — it stays in local memory. The title argument may be omitted when the body (--file or stdin) opens with a `# ` heading: that heading becomes the title.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteNew(cmd, *dir, args, informs, file, facet, component, gist, forbid, fromIdea, candidateFor, when, questions, force)
		},
	}
	cmd.Flags().StringVar(&informs, "informs", "", "comma-separated F-/E-/T-/B-/D-/RB-/N-/I- ids this note informs")
	cmd.Flags().StringVar(&file, "file", "", "file with the note body (defaults to piped stdin)")
	cmd.Flags().StringVar(&facet, "facet", "", "facets (comma-separated; closed set: infra,code,data,process,auth)")
	cmd.Flags().StringVar(&component, "component", "", "components (comma-separated subsystem/tool tags, e.g. gitea,kpack)")
	cmd.Flags().StringArrayVar(&when, "when", nil, "trigger that shows the note to an agent (repeatable): edit:<path>|edit:<dir>/**, bash:<words>, always, subject, or about:<words> to restrict it")
	cmd.Flags().StringVar(&gist, "gist", "", "the one line (at most 160 runes) an agent needs when the note shows up: what to do or avoid")
	cmd.Flags().StringArrayVar(&questions, "question", nil, "a question the note answers (repeatable, at most 5): the search finds the note by it")
	cmd.Flags().StringVar(&forbid, "forbid", "", "glossary term only: words the project does not use for it (comma-separated, at least 4 characters each)")
	cmd.Flags().StringVar(&fromIdea, "from-idea", "", "turn the active idea I-NNNN into this note in one commit: its title, body and tags are inherited (what you pass replaces them, per axis), the idea resolves pointing at the note and its sources follow (F-0571)")
	cmd.Flags().StringVar(&candidateFor, "candidate-for", "", "mark the note as a candidate for that linked base: a person promotes it there ('cerne note promote')")
	cmd.Flags().BoolVar(&force, "force", false, "bypass the duplicate-registration guard (F-0324) for a consciously distinct note, and accept a component near an existing one (E-0005; check 'cerne tags' first)")
	return verbs.MarkChatTool(cmd)
}

func runNoteNew(cmd *cobra.Command, dir string, args []string, informs, file, facet, component, gist, forbid, fromIdea, candidateFor string, when, questions []string, force bool) error {
	// An explicit --gist is validated even when blank (CreateNote reads "" as
	// none), before the body is read or anything is written.
	if cmd.Flags().Changed("gist") {
		g, err := domain.NormalizeGist(gist)
		if err != nil {
			return err
		}
		gist = g
	}
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	if fromIdea != "" && candidateFor != "" {
		return fmt.Errorf("--candidate-for does not go with --from-idea: make the note, then 'cerne note candidate <id> --for %s'", candidateFor)
	}
	if fromIdea != "" {
		return runNoteFromIdea(cmd, dir, args, fromIdea, body, informs, facet, component, gist, forbid, when, questions, force)
	}
	title, err := newTitle(args, body)
	if err != nil {
		return err
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	untagged := untaggedNotice(cmd, facet, component)
	var n store.Note
	if candidateFor != "" {
		n, err = app.CreateCandidateNote(ctx.repoDir, ctx.projDir, title, body, splitInforms(informs), splitInforms(facet), splitInforms(component), when, gist, splitInforms(forbid), force, candidateFor, questions...)
	} else {
		n, err = app.CreateNote(ctx.repoDir, ctx.projDir, title, body, splitInforms(informs), splitInforms(facet), splitInforms(component), when, gist, splitInforms(forbid), false, force, questions...)
	}
	if err != nil {
		return err
	}
	notice()
	// A note created with a body is already real content, committed and pushed
	// by CreateNote (CommitAndSnapshot) — there is nothing to fill or push.
	// Confirm it is synced and point at 'cerne pull', so the caller doesn't
	// pull+inspect just to verify a complete operation. A bodyless note is a
	// stub: keep the fill + push next step.
	if strings.TrimSpace(body) != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s created (active) with a body — already synced.\n", n.ID)
		untagged(n.ID)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s created (active). Next step: fill in the note at '.docs/current/notes/%s-<slug>.md' and run 'cerne push'.\n", n.ID, n.ID)
	untagged(n.ID)
	return nil
}

// runNoteFromIdea is `note new --from-idea` (F-0571): title and body are
// optional (the idea's are inherited) and the whole act is one backend commit.
func runNoteFromIdea(cmd *cobra.Command, dir string, args []string, ideaID, body, informs, facet, component, gist, forbid string, when, questions []string, force bool) error {
	title := ""
	if len(args) > 0 {
		if title = strings.TrimSpace(args[0]); title == "" {
			return errNewTitleRequired
		}
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	i, n, err := app.NoteFromIdea(ctx.repoDir, ctx.projDir, ideaID, app.NoteFromIdeaOptions{
		Title: title, Body: body, Gist: gist, When: when, Forbid: splitInforms(forbid), Questions: questions, Force: force,
		Informs: splitInforms(informs),
		Facets:  splitInforms(facet), SetFacets: cmd.Flags().Changed("facet"),
		Components: splitInforms(component), SetComponents: cmd.Flags().Changed("component"),
	})
	if err != nil {
		return err
	}
	notice()
	fmt.Fprintf(cmd.OutOrStdout(), "✓ %s created (active) from %s — idea %s is now %s, already synced.\n", n.ID, i.ID, i.ID, i.State)
	return nil
}

// readOptionalBody lives in stdinbody.go (F-0157): same contract, plus the
// readiness window that keeps an open silent stdin pipe from blocking forever.

// addDryRun adds --dry-run to a command that takes notes out (F-0725 crit. 4).
func addDryRun(cmd *cobra.Command) {
	cmd.Flags().Bool("dry-run", false, "show who cites the notes and write nothing")
}

func newNoteRetireCmd(dir *string) *cobra.Command {
	var reason string
	cmd := &cobra.Command{
		Use:   "retire <id>",
		Short: "Retire an obsolete note (goes to superseded, no successor; --reason required)",
		Long: "Moves a note from active to superseded WITHOUT a successor — for knowledge that no longer holds " +
			"(e.g. the feature the note informed already shipped). The note leaves the current state (.docs/CONTEXT.md) and " +
			"becomes searchable history ('cerne search --history'/'ask --history'). To swap it for a corrected version, use " +
			"'cerne note supersede --by'. 'cerne lint' flags (stale-note) notes whose --informs already closed.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteRetire(cmd, *dir, args[0], reason)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "reason for retiring (required)")
	addDryRun(cmd)
	return verbs.MarkLifecycle(cmd)
}

func runNoteRetire(cmd *cobra.Command, dir, id, reason string) error {
	// Validate the required reason before resolveProject so bad invocations
	// fail fast without touching origin. retire is supersede with no successor.
	if strings.TrimSpace(reason) == "" {
		return missingInput("--reason is required")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	// read before the write and outside the backend lock (F-0725)
	cites := app.WhoCites(ctx.repoDir, ctx.projDir, []string{id})
	if isDryRun(cmd) {
		if err := app.CheckNoteTransition(ctx.repoDir, ctx.projDir, id, "", reason); err != nil {
			return err
		}
		printDryRun(cmd.OutOrStdout(), cites, "", citeFolder(cites, dir))
		return nil
	}
	out, err := app.TransitionNote(ctx.repoDir, ctx.projDir, id, "", reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s retired: %s → %s\n", out.ID, out.From, out.To)
	printNoteCitations(cmd.OutOrStdout(), cites, "", citeFolder(cites, dir))
	return nil
}

func newNoteKeepCmd(dir *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "keep <id>",
		Short: "Mark a note as durable (lint stops flagging it as stale-note)",
		Long: "Marks an active note as durable knowledge: the human verdict that it still holds, even if it " +
			"informs (--informs) an already-closed feature/decision. The note stays active and materialized; " +
			"'cerne lint' stops flagging it as stale-note. Each call also renews the review stamp (date and actor) that 'cerne show' prints. To retire it for good, use 'cerne note retire'.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteKeep(cmd, *dir, args[0])
		},
	}
	return cmd
}

func runNoteKeep(cmd *cobra.Command, dir, id string) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	n, err := app.KeepNote(ctx.repoDir, ctx.projDir, id)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s marked as durable — 'cerne lint' no longer flags it (stale-note).\n", n.ID)
	return nil
}

func newNoteRetagCmd(dir *string) *cobra.Command {
	var facet, component string
	var force bool
	cmd := &cobra.Command{
		Use:   "retag <id>",
		Short: "Reset the tags (facet/component) of a note",
		Long: "Sets or replaces the tag axes of a note in any state, without creating a successor — preserves durable, " +
			"informs and body. Changes only the axis passed: 'retag N-0001 --component gitea' keeps the facets; " +
			"'--facet \"\"' clears the facets. A facet outside the closed set (infra,code,data,process,auth) is rejected.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteRetag(cmd, *dir, args[0], facet, component,
				cmd.Flags().Changed("facet"), cmd.Flags().Changed("component"), force)
		},
	}
	cmd.Flags().StringVar(&facet, "facet", "", "new facets (CSV; closed set) — empty clears")
	cmd.Flags().StringVar(&component, "component", "", "new components (CSV) — empty clears")
	cmd.Flags().BoolVar(&force, "force", false, forceComponentHelp)
	return cmd
}

func runNoteRetag(cmd *cobra.Command, dir, id, facet, component string, setFacets, setComponents, force bool) error {
	if !setFacets && !setComponents {
		return fmt.Errorf("provide at least --facet or --component")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	notice := componentNotice(cmd, ctx.repoDir, component)
	n, err := app.RetagNote(ctx.repoDir, ctx.projDir, id,
		splitInforms(facet), splitInforms(component), setFacets, setComponents, force)
	if err != nil {
		return err
	}
	notice()
	fmt.Fprintf(cmd.OutOrStdout(), "%s retagged — facets: [%s] · components: [%s]\n",
		n.ID, strings.Join(n.Facets, ", "), strings.Join(n.Components, ", "))
	return nil
}

func newNoteWhenCmd(dir *string) *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:   "when <id> [trigger...]",
		Short: "Set the triggers that show an active note to an agent (--clear removes them)",
		Long: "Replaces the declared triggers of an active note (F-0457). A trigger is edit:<path> — an exact repo-relative " +
			"path or <dir>/** — shown when an agent edits a matching file, or bash:<words> (e.g. 'bash:git tag') — shown when " +
			"an agent runs a command starting with those words. Two more say it with no event: always, a rule of every card, which only a person gives, and subject, only for who looks for its subject, which takes no other condition (F-0748). about:<word>[,<synonym>…] brings nothing and restricts: the note shows only when the card, or the file, command or request at hand, has one of the words (F-0816); one per note, not beside always or subject nor on a glossary term, and an agent is refused a word common to the delivered cards. --clear removes every trigger. " +
			"A superseded note is history and is refused.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteWhen(cmd, *dir, args[0], args[1:], clear)
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "remove every trigger")
	return cmd
}

// newNoteLinkCmd is reference link for a note (E-0005 criterion 14): a note
// with no trigger and no link reaches an agent only through a shared
// component, a file both cite or a search.
func newNoteLinkCmd(dir *string) *cobra.Command {
	var informs, unlink string
	cmd := &cobra.Command{
		Use:   "link <id>",
		Short: "Add or remove the entities an active note informs",
		Long: "Adds (--informs) or removes (--unlink) the F-/E-/T-/B-/D-/RB-/N-/I- targets of an active note, without " +
			"duplicating the ones already there. A linked note reaches the agent of the task it informs: the task " +
			"package (cerne context) and the index printed at feature start, work start --ref and handoff take list " +
			"it. Prints the final list.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(informs) == "" && strings.TrimSpace(unlink) == "" {
				return fmt.Errorf("provide at least --informs or --unlink")
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			n, absent, err := app.LinkNote(ctx.repoDir, ctx.projDir, args[0], splitInforms(informs), splitInforms(unlink))
			if err != nil {
				return err
			}
			if len(absent) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "not present: %s\n", strings.Join(absent, ", "))
			}
			list := "(none)"
			if len(n.Informs) > 0 {
				list = strings.Join(n.Informs, ", ")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s informs: %s\n", n.ID, list)
			return nil
		},
	}
	cmd.Flags().StringVar(&informs, "informs", "", "comma-separated F-/E-/T-/B-/D-/RB-/N-/I- ids to add")
	cmd.Flags().StringVar(&unlink, "unlink", "", "comma-separated ids to remove")
	return cmd
}

func runNoteWhen(cmd *cobra.Command, dir, id string, triggers []string, clear bool) error {
	switch {
	case clear && len(triggers) > 0:
		return fmt.Errorf("pass triggers or --clear, not both")
	case !clear && len(triggers) == 0:
		return fmt.Errorf("provide at least one trigger (edit:<path>, bash:<words>, always, subject or about:<words>), or --clear")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	n, err := app.SetNoteWhen(ctx.repoDir, ctx.projDir, id, triggers)
	if err != nil {
		return err
	}
	if len(n.When) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "%s has no triggers.\n", n.ID)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s when: %s\n", n.ID, strings.Join(n.When, ", "))
	return nil
}

func newNoteForbidCmd(dir *string) *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:   "forbid <id> [word...]",
		Short: "Set the words a glossary term replaces (--clear removes them)",
		Long: "Replaces the whole forbidden-word list of an active glossary note (F-0550): the words the project does " +
			"not use for the term in the note's title. Each word has at least 4 characters and is neither the term nor " +
			"another glossary term. 'cerne lint' warns (forbidden-term) about a document that uses one as a whole word " +
			"outside code. --clear empties the list. A superseded note is history and is refused.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteForbid(cmd, *dir, args[0], args[1:], clear)
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "remove every forbidden word")
	return cmd
}

func runNoteForbid(cmd *cobra.Command, dir, id string, words []string, clear bool) error {
	switch {
	case clear && len(words) > 0:
		return fmt.Errorf("pass words or --clear, not both")
	case !clear && len(words) == 0:
		return fmt.Errorf("provide at least one word, or --clear")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	n, err := app.SetNoteForbid(ctx.repoDir, ctx.projDir, id, words)
	if err != nil {
		return err
	}
	if len(n.Forbid) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "%s has no forbidden words.\n", n.ID)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s forbid: %s\n", n.ID, strings.Join(n.Forbid, ", "))
	return nil
}

func newNoteGistCmd(dir *string) *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:   "gist <id> [text]",
		Short: "Set the one-line gist the hooks show under an active note (--clear removes it)",
		Long: "Replaces the gist of an active note (F-0459): the one line, at most 160 runes, an agent needs when the " +
			"note shows up — what to do or avoid, not the subject (the title has it). The edit and command note blocks " +
			"of the hooks print it under the note's line. The words after the id are joined with one space; a gist " +
			"that starts with '-' goes after '--' (cerne note gist N-0001 -- \"-R alone does not override origin\"). " +
			"--clear removes the gist. A superseded note is history and is refused.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteGist(cmd, *dir, args[0], strings.Join(args[1:], " "), clear)
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "remove the gist")
	return cmd
}

func runNoteGist(cmd *cobra.Command, dir, id, gist string, clear bool) error {
	if clear && gist != "" {
		return fmt.Errorf("pass a gist or --clear, not both")
	}
	if !clear { // a blank text is refused like note new --gist (ErrEmptyGist)
		g, err := domain.NormalizeGist(gist)
		if err != nil {
			return fmt.Errorf("%w (or --clear to remove the gist)", err)
		}
		gist = g
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	n, err := app.SetNoteGist(ctx.repoDir, ctx.projDir, id, gist)
	if err != nil {
		return err
	}
	if n.Gist == "" {
		fmt.Fprintf(cmd.OutOrStdout(), "%s has no gist.\n", n.ID)
		return nil
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s gist: %s\n", n.ID, n.Gist)
	return nil
}

func newNoteSupersedeCmd(dir *string) *cobra.Command {
	var by, reason, title, file, gist string
	cmd := &cobra.Command{
		Use:   "supersede <id>",
		Short: "Supersede or retire a note, or correct it with a new body (--reason required)",
		Long: "Moves a note from active to superseded. With --by, the successor note supersedes it (the corrected " +
			"knowledge materializes in its place); with a body (--file or piped stdin), the successor is created from it " +
			"in the same commit, titled by --title, else the body's '# ' heading, else the old title, with the old note's " +
			"facets, components, informs, triggers and (a glossary term) forbidden words; its gist is --gist's, never the old one; with neither, the note is simply retired. The old note becomes " +
			"searchable history ('cerne search --history'/'ask --history').",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteSupersede(cmd, *dir, args[0], by, reason, title, file, gist)
		},
	}
	cmd.Flags().StringVar(&by, "by", "", "id of the note that supersedes (optional; empty = just retire)")
	cmd.Flags().StringVar(&reason, "reason", "", "reason for the supersession/retirement (required)")
	cmd.Flags().StringVar(&title, "title", "", "title of the successor a body creates (default: the body's '# ' heading, else the old title)")
	cmd.Flags().StringVar(&file, "file", "", "file with the successor's body (defaults to piped stdin)")
	cmd.Flags().StringVar(&gist, "gist", "", "the successor's one line (at most 160 runes) an agent needs when the note shows up; with a body only")
	addDryRun(cmd)
	return verbs.MarkLifecycle(cmd)
}

func runNoteSupersede(cmd *cobra.Command, dir, id, by, reason, title, file, gist string) error {
	// Validate the required reason before resolveProject so bad invocations
	// fail fast without touching origin.
	if strings.TrimSpace(reason) == "" {
		return missingInput("--reason is required")
	}
	// An explicit --gist is validated even when blank, as note new does.
	if cmd.Flags().Changed("gist") {
		g, err := domain.NormalizeGist(gist)
		if err != nil {
			return err
		}
		gist = g
	}
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	withBody := strings.TrimSpace(body) != ""
	if withBody && by != "" {
		return fmt.Errorf("a body and --by do not go together: --by names an existing successor, a body creates one")
	}
	if !withBody && cmd.Flags().Changed("title") {
		return fmt.Errorf("--title names the successor a body creates: pass the body with --file or on stdin")
	}
	if !withBody && cmd.Flags().Changed("gist") {
		return fmt.Errorf("--gist is the one line of the successor a body creates: pass the body with --file or on stdin")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	// read before the write and outside the backend lock (F-0725)
	cites := app.WhoCites(ctx.repoDir, ctx.projDir, []string{id})
	if isDryRun(cmd) {
		successor := by
		if withBody {
			successor = "the new note"
			cites.AddSuccessor(successor, title, body, gist)
			err = app.CheckNoteSupersede(ctx.repoDir, ctx.projDir, []string{id}, title, body, gist, reason, false, false)
		} else {
			err = app.CheckNoteTransition(ctx.repoDir, ctx.projDir, id, by, reason)
		}
		if err != nil {
			return err
		}
		printDryRun(cmd.OutOrStdout(), cites, successor, citeFolder(cites, dir))
		return nil
	}
	if withBody {
		out, succ, err := app.SupersedeNoteWithContent(ctx.repoDir, ctx.projDir, id, title, body, gist, reason)
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "✓ %s created (active) with a body — already synced. %s: %s → %s\n", succ.ID, out.ID, out.From, out.To)
		// What the successor carries, so a client needs no show to check it.
		g := "none"
		if succ.Gist != "" {
			g = succ.Gist
		} else if old, err := store.LoadNote(ctx.repoDir, out.ID); err == nil && old.Gist != "" {
			g = fmt.Sprintf("none (%s had one; set it with --gist, or gist through MCP)", out.ID)
		}
		list := func(v []string) string {
			if len(v) == 0 {
				return "—"
			}
			return strings.Join(v, ", ")
		}
		fmt.Fprintf(cmd.OutOrStdout(), "  %s inherits from %s: facets %s · components %s · informs %s · when %s; gist: %s\n",
			succ.ID, out.ID, list(succ.Facets), list(succ.Components), list(succ.Informs), list(succ.When), g)
		printLeftQuestions(cmd.OutOrStdout(), ctx.repoDir, []string{id}, succ.ID)
		cites.AddSuccessor(succ.ID, succ.Title, body, succ.Gist)
		printNoteCitations(cmd.OutOrStdout(), cites, succ.ID, citeFolder(cites, dir))
		return nil
	}
	out, err := app.TransitionNote(ctx.repoDir, ctx.projDir, id, by, reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s → %s\n", out.ID, out.From, out.To)
	printNoteCitations(cmd.OutOrStdout(), cites, by, citeFolder(cites, dir))
	return nil
}

// untaggedNotice returns the call that, once the entity is recorded, says it has
// no facet and no component and how to tag the next one (F-0536 crit. 2); it does
// nothing when either flag carries a value. The line follows the success line, so
// an MCP client that gets this output unchanged sees it.
func untaggedNotice(cmd *cobra.Command, facet, component string) func(id string) {
	if len(splitInforms(facet))+len(splitInforms(component)) > 0 {
		return func(string) {}
	}
	return func(id string) {
		fmt.Fprintf(cmd.OutOrStdout(), "  %s has no tag: next time pass a facet (%s) or a component from cerne tags (MCP: the tags tool)\n", id, strings.Join(domain.ValidFacets, ", "))
	}
}

func newNoteMergeCmd(dir *string) *cobra.Command {
	var reason, title, file, gist string
	var force bool
	cmd := &cobra.Command{
		Use:   "merge <id> <id> [<id>...]",
		Short: "Merge several active notes into one new note you write (--reason required)",
		Long: "Replaces two or more active notes by one new note, in one commit. You write the body (--file or piped " +
			"stdin): the command never joins the old bodies. The new note is titled by --title, else the body's '# ' " +
			"heading, else the first note's title; it inherits the union of the old notes' facets, components, informs, " +
			"triggers and forbidden words, and every live reference and active decision that informs an old note " +
			"informs it too. Each old note becomes superseded history pointing at it. The duplicate guard skips the old " +
			"notes; --force passes a similar live note. Nothing is written when any note is missing or not active.",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNoteMerge(cmd, *dir, args, reason, title, file, gist, force)
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "why these notes are one (required)")
	cmd.Flags().StringVar(&title, "title", "", "title of the new note (default: the body's '# ' heading, else the first note's title)")
	cmd.Flags().StringVar(&file, "file", "", "file with the new note's body (defaults to piped stdin)")
	cmd.Flags().StringVar(&gist, "gist", "", "the new note's one line (at most 160 runes); empty = none")
	cmd.Flags().BoolVar(&force, "force", false, "register even when a similar live note exists")
	addDryRun(cmd)
	return cmd
}

func runNoteMerge(cmd *cobra.Command, dir string, ids []string, reason, title, file, gist string, force bool) error {
	if strings.TrimSpace(reason) == "" {
		return missingInput("--reason is required")
	}
	if cmd.Flags().Changed("gist") {
		g, err := domain.NormalizeGist(gist)
		if err != nil {
			return err
		}
		gist = g
	}
	body, err := readOptionalBody(cmd, file)
	if err != nil {
		return err
	}
	if strings.TrimSpace(body) == "" {
		return missingInput("the new note's body is required: write it and pass it with --file or on stdin (merge never joins the old bodies)")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	// read before the write and outside the backend lock (F-0725)
	cites := app.WhoCites(ctx.repoDir, ctx.projDir, ids)
	if isDryRun(cmd) {
		if err := app.CheckNoteSupersede(ctx.repoDir, ctx.projDir, ids, title, body, gist, reason, true, force); err != nil {
			return err
		}
		cites.AddSuccessor("the new note", title, body, gist)
		printDryRun(cmd.OutOrStdout(), cites, "the new note", citeFolder(cites, dir))
		return nil
	}
	_, succ, err := app.MergeNotes(ctx.repoDir, ctx.projDir, ids, title, body, gist, reason, force)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "✓ %s created (active) — already synced. Superseded: %s\n", succ.ID, strings.Join(ids, ", "))
	printLeftQuestions(cmd.OutOrStdout(), ctx.repoDir, ids, succ.ID)
	cites.AddSuccessor(succ.ID, succ.Title, body, succ.Gist)
	printNoteCitations(cmd.OutOrStdout(), cites, succ.ID, citeFolder(cites, dir))
	return nil
}
