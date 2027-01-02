package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// errDreamNotesMode: the pass over the notes needs an agent that opens the code (F-0724).
var errDreamNotesMode = errors.New("cerne dream --notes needs an agent that opens the code")

// dreamNotesRel is the request ("md") or the answer ("json") of one part of
// the pass over the notes.
func dreamNotesRel(part int, ext string) string {
	return fmt.Sprintf(".docs/dream/.pending/notes-%d.%s", part, ext)
}

// dreamPassRel is dreamNotesRel, or the short pass's file (F-0801): its names
// are its own, so neither pass clears the other's.
func dreamPassRel(due bool) func(part int, ext string) string {
	if !due {
		return dreamNotesRel
	}
	return func(part int, ext string) string { return fmt.Sprintf(".docs/dream/.pending/due-%d.%s", part, ext) }
}

// dreamPassCommand is the command that runs the pass.
func dreamPassCommand(due bool) string {
	if due {
		return "cerne dream --notes --due"
	}
	return "cerne dream --notes"
}

// dreamNotesDir holds the requests, the answers and the pass they belong to.
func dreamNotesDir(projDir string) string {
	return filepath.Join(projDir, filepath.FromSlash(path.Dir(dreamNotesRel(1, "md"))))
}

// dreamNotesRunIn reports whether the pass over the notes runs in this mode. A
// CLI agent's mode is the detected default of who works with one: the request
// goes to files all the same, and the agent at hand answers it.
func dreamNotesRunIn(mode string) bool { return mode == llm.ModeDelegation || linksCLIAgent(mode) }

// runDreamNotes is cerne dream --notes: it writes the request of the review of
// the notes for the agent, or, with ingest, queues what it answered. due is the
// short one, over the notes in the wrong place or with no condition (F-0820).
func runDreamNotes(cmd *cobra.Command, dir string, ingest, due bool) error {
	ctx, err := dreamProject(dir)
	if err != nil {
		return err
	}
	if ingest {
		return ingestDreamNotes(cmd, ctx, due)
	}
	if mode := llm.ResolveMode(ctx.cfg.LLM.Mode); !dreamNotesRunIn(mode) {
		return fmt.Errorf("%w, and the mode %s sends the request to a model through an API: run 'cerne settings set llm.mode delegation --scope project', then ask your agent to run '%s'", errDreamNotesMode, mode, dreamPassCommand(due))
	}
	out, cacheDir, focus := cmd.OutOrStdout(), filepath.Dir(ctx.repoDir), project.DreamFocus(ctx.projDir)
	if due {
		pass, request, counts, err := app.BuildDreamNotesDue(ctx.repoDir, ctx.projDir, cacheDir, focus, dreamPassRel(true)(1, "json"), time.Now())
		if err != nil {
			return err
		}
		if len(pass.Hashes) == 0 {
			fmt.Fprintln(out, "No note waits for a review of its place or for a condition.")
			return nil
		}
		what := fmt.Sprintf("%d note(s): %d with signals from the cards, %d only for lack of a condition, %d left for the next pass", len(pass.Hashes), counts.Signal, counts.Bare, counts.Left)
		return writeDreamNotes(cmd, ctx, pass, []string{request}, what)
	}
	instr, err := harness.ProjectInstructionFiles(ctx.projDir)
	if err != nil {
		return err
	}
	pass, parts, err := app.BuildDreamNotes(ctx.repoDir, ctx.projDir, cacheDir, focus, dreamNotesRel, time.Now(), instr...)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		fmt.Fprintln(out, "No active notes to review.")
		return nil
	}
	return writeDreamNotes(cmd, ctx, pass, parts, fmt.Sprintf("%d active note(s) in %d part(s)", len(pass.Hashes), len(parts)))
}

// writeDreamNotes writes the request of pass in the place of the one before it
// and says what to do with it; what is what the pass reads, in words.
func writeDreamNotes(cmd *cobra.Command, ctx projCtx, pass app.DreamNotesPass, parts []string, what string) error {
	out, rel := cmd.OutOrStdout(), dreamPassRel(pass.Due)
	pending := dreamNotesDir(ctx.projDir)
	if err := os.MkdirAll(pending, 0o755); err != nil {
		return err
	}
	prev, _ := app.LoadDreamNotesPass(pending, pass.Due) // none yet: nothing to reuse
	// Only this pass's files: an earlier review's part would be read as an answer.
	prefix, _, _ := strings.Cut(path.Base(rel(1, "md")), "-")
	old, _ := filepath.Glob(filepath.Join(pending, prefix+"-*"))
	for _, f := range old {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	for i, text := range parts {
		if err := os.WriteFile(filepath.Join(ctx.projDir, filepath.FromSlash(rel(i+1, "md"))), []byte(text), 0o644); err != nil {
			return err
		}
	}
	carrier, line := carryDreamPass(cmd, ctx, true, prev.DreamCarrier)
	pass.DreamCarrier = carrier
	if err := app.SaveDreamNotesPass(pending, pass); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s, ~%d tokens to read (estimate: half of the characters).\n", what, app.EstimateLinkTokens(parts))
	for i := range parts {
		fmt.Fprintf(out, "  answer %s into %s\n", rel(i+1, "md"), rel(i+1, "json"))
	}
	if pass.Due {
		fmt.Fprintf(out, "Answer it, opening the code each note talks about, then run '%s --ingest'.\n", dreamPassCommand(true))
	} else {
		fmt.Fprintln(out, "Answer every part, opening the code each note talks about (one subagent per part, when your harness has them), then run 'cerne dream --notes --ingest'.")
	}
	if line != "" {
		fmt.Fprintln(out, line) // last: a cut output keeps it for the bind hook
	}
	return nil
}

// readDreamParts reads the answers of pass: the parts read, the ones with none
// yet and the ones that are not an answer.
func readDreamParts(ctx projCtx, pass app.DreamNotesPass) (raw []app.RawDreamNote, answered []int, missing []string, unreadable []error) {
	for i := 1; i <= pass.Parts; i++ {
		rel := dreamPassRel(pass.Due)(i, "json")
		data, err := os.ReadFile(filepath.Join(ctx.projDir, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, rel)
			continue
		}
		var got []app.RawDreamNote
		if err == nil {
			got, err = app.ParseDreamNotes(string(data))
		}
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("%s: %w", rel, err))
			continue
		}
		answered = append(answered, i)
		raw = append(raw, got...)
	}
	return raw, answered, missing, unreadable
}

func ingestDreamNotes(cmd *cobra.Command, ctx projCtx, due bool) error {
	out, run := cmd.OutOrStdout(), dreamPassCommand(due)
	pass, err := app.LoadDreamNotesPass(dreamNotesDir(ctx.projDir), due)
	if err != nil {
		return fmt.Errorf("%w — run '%s' first", err, run)
	}
	raw, answered, missing, unreadable := readDreamParts(ctx, pass)
	if len(answered) == 0 {
		if len(unreadable) > 0 {
			return errors.Join(unreadable...)
		}
		return fmt.Errorf("no part has an answer yet: answer %s into %s, then run '%s --ingest'", dreamPassRel(due)(1, "md"), dreamPassRel(due)(1, "json"), run)
	}
	got, err := app.IngestDreamNotes(ctx.repoDir, ctx.projDir, pass, answered, raw, delegatedRun(pass.DreamCarrier, pass.At.UTC().Format(time.RFC3339Nano)), time.Now())
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Queued %d proposal(s) from %d received, over %d of %d part(s).\n", len(got.Queued), got.Received, len(answered), pass.Parts)
	if len(missing) > 0 {
		fmt.Fprintf(out, "No answer for: %s. Answer it and run '%s --ingest' again: what is queued already is not queued twice.\n", strings.Join(missing, ", "), run)
	}
	for _, err := range unreadable {
		fmt.Fprintf(out, "Unreadable answer: %v\n", err)
	}
	printDueGaps(out, got)
	if len(got.Dropped) > 0 {
		n := 0
		var reasons []string
		for reason, targets := range got.Dropped {
			n += len(targets)
			reasons = append(reasons, reason+": "+strings.Join(targets, "; "))
		}
		slices.Sort(reasons)
		fmt.Fprintf(out, "Dropped %d:\n  - %s\n", n, strings.Join(reasons, "\n  - "))
	}
	if len(got.Queued) > 0 {
		fmt.Fprintln(out, "A person reviews them with 'cerne dream pending' or on the Dreaming screen of cerne ui.")
	}
	printDreamLeftOut(out, got.LeftOut, got.LeftOutTotal)
	if len(missing)+len(unreadable) == 0 {
		return finishDreamNotes(cmd, ctx, pass)
	}
	return nil
}

// finishDreamNotes closes the work of a pass collected whole, unless the other
// pass over the notes is on it and still to be collected: that one closes it
// then, and the cost of both is on it (F-0801).
func finishDreamNotes(cmd *cobra.Command, ctx projCtx, pass app.DreamNotesPass) error {
	dir := dreamNotesDir(ctx.projDir)
	pass.Collected = true
	if err := app.SaveDreamNotesPass(dir, pass); err != nil {
		return err
	}
	other, err := app.LoadDreamNotesPass(dir, !pass.Due)
	if err != nil || pass.Work == "" || pass.Shared || other.Work != pass.Work || other.Collected {
		closeDreamWork(cmd, ctx, pass.DreamCarrier)
		return nil
	}
	other.Shared = false
	if err := app.SaveDreamNotesPass(dir, other); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s stays open: it carries another pass too, and '%s --ingest' closes it.\n", pass.Work, dreamPassCommand(!pass.Due))
	return nil
}

// printDreamNotesSums opens 'cerne dream pending' when the pass over the notes
// left something to decide.
func printDreamNotesSums(out io.Writer, views []app.DreamView) {
	if t := app.SumDreamNotes(views); t.Leave > 0 {
		fmt.Fprintf(out, "Review of the notes: %d note(s) would leave and %d would enter; their text goes from %d to %d characters.\n\n", t.Leave, t.Enter, t.Before, t.After)
	}
}

// printDreamConditions lists the proposals that only say when a note holds,
// grouped by the condition proposed, one line per note (F-0748), and returns
// the others.
func printDreamConditions(out io.Writer, views []app.DreamView) []app.DreamView {
	var rest []app.DreamView
	var order []string
	groups := map[string][]app.DreamView{}
	for _, v := range views {
		if v.Kind != "trigger" || v.NewWhen == nil || len(*v.NewWhen) == 0 || v.NewComponents != nil || v.Stale() {
			rest = append(rest, v)
			continue
		}
		key := strings.Join(slices.Sorted(slices.Values(*v.NewWhen)), ", ")
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], v)
	}
	for _, key := range order {
		var refs []string
		for _, v := range groups[key] {
			refs = append(refs, app.DreamLabel(v.DreamProposal))
		}
		notes := "notes"
		if len(refs) == 1 {
			notes = "note"
		}
		fmt.Fprintf(out, "condition %s  (%d %s)  accept: cerne dream accept %s\n", key, len(refs), notes, strings.Join(refs, " "))
		for i, v := range groups[key] {
			fmt.Fprintf(out, "  #%s  %s  %s | %s\n", refs[i], v.Target, v.TargetTitle, strings.Join(dreamConditionFacts(v), " | "))
		}
	}
	if len(order) > 0 && len(rest) > 0 {
		fmt.Fprintln(out)
	}
	return rest
}

// dreamConditionFacts is what a person decides a condition with, in one line.
func dreamConditionFacts(v app.DreamView) []string {
	facts := []string{dreamFired(*v.NewWhen, v.Fired)}
	facts = append(facts, app.DreamMissLines(v.DreamProposal)...)
	for _, n := range v.Notes {
		if n.Helped+n.Noise > 0 {
			facts = append(facts, fmt.Sprintf("helped on %d%s, noise on %d", n.Helped, app.WithStar(n.Starred), n.Noise))
		}
	}
	if v.Gist != "" {
		facts = append(facts, "new gist: "+v.Gist)
	} else if v.TargetGist != "" {
		facts = append(facts, "gist: "+v.TargetGist)
	}
	if len(v.WhenBefore) > 0 {
		facts = append(facts, "was: "+strings.Join(v.WhenBefore, ", "))
	}
	return append(facts, "why: "+strings.Join(strings.Fields(v.Reason), " "))
}

// dreamFired says where the condition when would have fired.
func dreamFired(when []string, f *store.DreamFired) string {
	switch {
	case slices.Contains(when, domain.TriggerAlways):
		return "every card"
	case slices.Contains(when, domain.TriggerSubject):
		return "no card: only a search brings it"
	case f == nil:
		return "past cards: not counted"
	case f.Cards == 0:
		return "past cards: no record"
	}
	s := fmt.Sprintf("would have fired in %d of %d past cards", f.Matched, f.Cards)
	if f.NoRecord > 0 {
		s += fmt.Sprintf(" (%d: no record)", f.NoRecord)
	}
	return s
}

// dreamCitedFilesMax is how many of the files that cite a note pending names;
// the Dreaming screen opens with as many (citedFilesMax in Dreaming.tsx).
const dreamCitedFilesMax = 5

// printDreamNote is one proposal of the pass over the notes as a person decides
// it, or a stale one of either pass.
func printDreamNote(out io.Writer, v app.DreamView) {
	title := v.TargetTitle
	if v.Title != "" {
		title = v.Title
	}
	head := fmt.Sprintf("#%s  %s  %s  %s", app.DreamLabel(v.DreamProposal), v.Kind, strings.ReplaceAll(v.Target, ",", ", "), title)
	until := map[string]string{app.DreamStaleCheck: "that card is done or rejected", app.DreamStaleNoFlow: "the flow is turned on"}
	if when := until[v.StaleWhy]; when != "" {
		fmt.Fprintf(out, "%s  waiting: %s\n    it can be accepted once %s\n", head, app.DreamStaleText(v.StaleNote, v.StaleWhy), when)
		return
	}
	if v.Stale() {
		fmt.Fprintf(out, "%s  stale: %s\n    close it with 'cerne dream reject %s'\n", head, app.DreamStaleText(v.StaleNote, v.StaleWhy), app.DreamLabel(v.DreamProposal))
		return
	}
	if v.Kind == "conflict" {
		if len(v.Sides) != 2 {
			fmt.Fprintf(out, "%s\n    its sides are gone, as after an older cerne rewrote the queue: close it with 'cerne dream reject %s'\n", head, app.DreamLabel(v.DreamProposal))
			return
		}
		printDreamConflict(out, v)
		return
	}
	line := func(label, text string) { fmt.Fprintf(out, "    %s: %s\n", label, text) }
	block := func(label, text string) {
		fmt.Fprintf(out, "    %s:\n      | %s\n", label, strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n      | "))
	}
	fmt.Fprintln(out, head)
	if v.Why != "" {
		line("why", v.Why+": "+v.Reason)
	} else {
		line("why", v.Reason)
	}
	if v.Kind == "check" {
		k := v.Check
		if k == nil {
			fmt.Fprintf(out, "    the check is gone, as after an older cerne rewrote the queue: close it with 'cerne dream reject %s'\n", app.DreamLabel(v.DreamProposal))
			return
		}
		line("accepting", "opens a card for the check; "+v.Target+" does not change")
		accept := "cerne dream accept " + app.DreamLabel(v.DreamProposal) // with every answer it waits for
		if len(v.Modules) > 0 {
			accept += " --module <module>"
		}
		if len(v.Capabilities) > 0 {
			accept += " --capability C-…"
		}
		if len(v.Modules) > 0 {
			line("module", fmt.Sprintf("say which one the card is of (%s): %s", strings.Join(v.Modules, ", "), accept))
		}
		if len(v.Capabilities) > 0 {
			line("capability", "say which one the card is of (cerne capability list --tree): "+accept)
		}
		line("rule", k.Rule)
		kind := "a " + k.How + " in " + k.Where
		if k.Warns {
			kind += " that warns and lets the work go on"
		}
		line("check", kind)
		// not block: it trims, and the indentation of an example is part of it
		for _, x := range [][2]string{{"passes", k.Passes}, {"fails", k.Fails}} {
			fmt.Fprintf(out, "    %s:\n", x[0])
			for _, g := range doclang.DreamExampleGroups(x[1]) { // one case per line
				if g.Head != "" {
					fmt.Fprintf(out, "      %s\n", strings.ReplaceAll(g.Head, "\n", "\n      "))
				}
				for _, c := range g.Cases {
					fmt.Fprintf(out, "      | %s\n", c)
				}
			}
		}
		line("message", k.Message)
		for _, e := range v.Proof {
			line("proof", fmt.Sprintf("%s: %q", e.Note, e.Text))
		}
		return
	}
	if v.Kind == "errata" { // of a runbook (F-0734): no note changes
		if v.SourceNote != "" {
			line("from note", v.SourceNote+" (it stays as it is)")
		}
		block("runbook now", v.Current)
		block("add to it", v.Text)
		return
	}
	splits := v.Keeps != ""
	if v.Kind == "runbook" {
		if splits {
			line("accepting", "the note splits into a note and a runbook")
		} else {
			line("accepting", "the note becomes a runbook")
		}
		if len(v.NoteTriggers) > 0 {
			line("warning", "the note stops showing up on "+strings.Join(v.NoteTriggers, ", ")+": a runbook has no trigger")
		}
	}
	moves := v.Kind == "trigger" // the note changes place: no text, nothing leaves
	if moves {
		printDreamPlace(out, "triggers", v.WhenBefore, v.NewWhen)
		printDreamPlace(out, "components", v.ComponentsBefore, v.NewComponents)
	}
	for _, e := range v.Proof {
		where := e.File + e.Entity + e.Note // exactly one is set
		if e.Text == "" {
			line("proof", where+" says the same")
			continue
		}
		line("proof", fmt.Sprintf("%s: %q", where, e.Text))
	}
	if v.Kind != "retire" && !moves {
		line("left out", dreamList(v.Removed, "; "))
	}
	if l := v.Lost; l != nil {
		var lost []string
		for _, x := range []struct {
			name  string
			items []string
		}{{"triggers", l.When}, {"components", l.Components}, {"links", l.Links}} {
			if len(x.items) > 0 {
				lost = append(lost, x.name+" "+strings.Join(x.items, ", "))
			}
		}
		line("lost with it", fmt.Sprintf("%s (%s stays as it is, without them)", strings.Join(lost, "; "), v.Proof[0].Note))
	}
	if v.Unmeasured {
		line("use", "not measured on this machine")
	} else {
		var use []string
		for _, n := range v.Notes {
			use = append(use, fmt.Sprintf("%s %d deliveries, %d uses", n.ID, n.Deliveries, n.Uses))
		}
		line("use", strings.Join(use, "; "))
	}
	if v.FeedbackUnread {
		line("cards", "not read (the event log did not open)")
	}
	for _, n := range v.Notes {
		if n.Helped+n.Noise > 0 {
			line("cards", n.ID+" "+n.Line())
		}
	}
	if moves {
		return
	}
	if v.CitesUnread {
		line("cited by", "not read (git or the search index did not answer)")
	} else {
		if n := len(v.CitedFiles); n > dreamCitedFilesMax {
			line(fmt.Sprintf("files that cite it (%d)", n), fmt.Sprintf("%s and %d more: 'cerne dream pending --json' lists all", strings.Join(v.CitedFiles[:dreamCitedFilesMax], ", "), n-dreamCitedFilesMax))
		} else {
			line("files that cite it", dreamList(v.CitedFiles, ", "))
		}
		line("documents that cite it", dreamList(v.CitedDocs, ", "))
	}
	block("before", v.Current)
	switch {
	case v.Kind == "retire":
		line("after", "the note leaves")
		return
	case v.Kind != "runbook":
		line("gist", v.Gist)
		block("after", v.Text)
		return
	case splits:
		line("gist", v.Gist)
		block("stays as a note", v.Keeps)
	default:
		line("after", "the note leaves and points at the runbook")
	}
	block("runbook", v.Text)
}

// printDreamConflict is a contradiction as a person decides it (F-0735): the
// question, what each side says and what follows from each choice. None is
// marked nor recommended.
func printDreamConflict(out io.Writer, v app.DreamView) {
	ref := app.DreamLabel(v.DreamProposal)
	a, b := v.Sides[0].ID, v.Sides[1].ID
	// each quote with what follows from it and its answer, then what settles it,
	// why they cannot both hold, and the long texts last
	fmt.Fprintf(out, "#%s  conflict  %s / %s  %s\n", ref, a, b, v.Question)
	for i, s := range v.Sides {
		name := s.ID
		if t := v.SidesSeen[i].Title; t != "" {
			name += " (" + t + ")"
		}
		fmt.Fprintf(out, "    %s says: \"%s\"\n", name, flatTitle(s.Quote))
		if s.Stake != "" { // queued before stakes existed
			fmt.Fprintf(out, "      if it holds: %s\n", s.Stake)
		}
		fmt.Fprintf(out, "      choose: cerne dream accept %s --keep %s\n", ref, s.ID)
	}
	each := app.DreamHasEachCase(v.DreamProposal)
	if each {
		fmt.Fprintf(out, "    each in its case: %s\n      choose: cerne dream accept %s --keep both\n", v.When, ref)
	}
	fmt.Fprintf(out, "    both hold, there is no contradiction (the proposal leaves, both texts stay as they are): cerne dream reject %s --reason \"both hold\"\n", ref)
	if v.Settle != "" {
		fmt.Fprintf(out, "    to find out: %s\n", v.Settle)
	}
	fmt.Fprintf(out, "    why: %s\n", v.Reason)
	block := func(text string) {
		fmt.Fprintf(out, "      | %s\n", strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n      | "))
	}
	// what side i becomes: when is the answer that writes it, reason its way
	// with a decision
	writes := func(when string, i int, reason string, w store.DreamOwn) {
		id := v.Sides[i].ID
		switch {
		case strings.HasPrefix(id, "N-"):
			fmt.Fprintf(out, "    %s, %s is replaced by:\n", when, id)
			block(w.Text)
			fmt.Fprintf(out, "      gist: %s\n      left out: %s\n", w.Gist, dreamList(w.Removed, "; "))
		case strings.HasPrefix(id, "D-"):
			if reason == "each in its case" {
				fmt.Fprintf(out, "    %s, %s gives way to a new decision, which you record. Until then the old text still contradicts the new note:\n", when, id)
			} else {
				fmt.Fprintf(out, "    %s, %s stays as it is (cerne does not change a decision). What a new one would say:\n", when, id)
			}
			block(w.Text)
			if reason == "each in its case" {
				fmt.Fprintln(out, "      the commands come after you accept: first 'cerne decision new', then the supersede")
				return
			}
			fmt.Fprintf(out, "      then: cerne decision supersede %s --by D-NNNN --reason \"%s\"\n", id, reason)
		default:
			if reason == "each in its case" {
				fmt.Fprintf(out, "    %s, %s says this with your edit: from line %d on, in the place of the words quoted above (until then the old text still contradicts the new note):\n", when, id, v.SidesSeen[i].Line)
			} else {
				fmt.Fprintf(out, "    %s, edit %s yourself (cerne does not change it): from line %d on, put this in the place of the words quoted above:\n", when, id, v.SidesSeen[i].Line)
			}
			block(w.Text)
		}
	}
	for i, s := range v.Sides {
		other := v.Sides[1-i].ID
		if strings.HasPrefix(other, "N-") {
			fmt.Fprintf(out, "    %s now:\n", other)
			block(v.SidesSeen[1-i].Current)
		}
		writes("if "+s.ID+" holds", 1-i, s.ID+" holds", store.DreamOwn{Text: s.Other, Gist: s.Gist, Removed: s.Removed})
	}
	if each {
		for i, s := range v.Sides {
			writes("with each in its case", i, "each in its case", *s.Own)
		}
	}
}

// printDreamPlace is one list of a "trigger" proposal, before and after, with
// what enters and leaves in words.
func printDreamPlace(out io.Writer, name string, before []string, after *[]string) {
	if after == nil {
		fmt.Fprintf(out, "    %s: %s (unchanged)\n", name, dreamList(before, ", "))
		return
	}
	var changes []string
	for _, c := range []struct {
		word     string
		of, lack []string
	}{{"added", *after, before}, {"removed", before, *after}} {
		only := slices.DeleteFunc(slices.Clone(c.of), func(x string) bool { return slices.Contains(c.lack, x) })
		if len(only) > 0 {
			changes = append(changes, c.word+": "+strings.Join(only, ", "))
		}
	}
	fmt.Fprintf(out, "    %s before: %s\n", name, dreamList(before, ", "))
	fmt.Fprintf(out, "    %s after: %s (%s)\n", name, dreamList(*after, ", "), strings.Join(changes, "; "))
}

func dreamList(items []string, sep string) string {
	if len(items) == 0 {
		return "nothing"
	}
	return strings.Join(items, sep)
}

// acceptDreams applies the proposals of refs one by one, each in its own
// commit: what fails is said and does not stop the others. With a single one
// its error is the command's.
func acceptDreams(out io.Writer, refs []string, accept func(ref string) (app.DreamAccepted, error)) error {
	var failed []error
	for _, ref := range refs {
		got, err := accept(ref)
		if err == nil {
			printDreamAccepted(out, got)
			continue
		}
		if len(refs) == 1 {
			return err
		}
		fmt.Fprintf(out, "#%s not accepted: %v\n", ref, err)
		failed = append(failed, err)
	}
	if len(failed) > 0 {
		return &dreamSomeFailed{failed: failed, of: len(refs)}
	}
	return nil
}

// dreamSomeFailed ends an accept of several where some failed: each cause was
// printed in its turn, so the message only counts them.
type dreamSomeFailed struct {
	failed []error
	of     int
}

func (e *dreamSomeFailed) Error() string {
	return fmt.Sprintf("%d of %d proposals were not accepted; the reasons are above", len(e.failed), e.of)
}

func (e *dreamSomeFailed) Unwrap() []error { return e.failed }

// dreamRefs checks every reference before any is applied and drops the
// repeated ones.
func dreamRefs(args []string) ([]string, error) {
	var refs []string
	for _, a := range args {
		n, personal, err := app.ParseDreamRef(a)
		if err != nil {
			return nil, err
		}
		p := store.DreamProposal{N: n}
		if personal {
			p.Scope = "personal"
		}
		if ref := app.DreamLabel(p); !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	return refs, nil
}

// printDueGaps says what a collection left out of the answer (F-0820).
func printDueGaps(out io.Writer, got app.DreamNotesIngest) {
	for _, line := range got.Refused {
		fmt.Fprintln(out, line)
	}
	if len(got.Unanswered) > 0 {
		fmt.Fprintf(out, "No proposal and no reason for %d note(s): %s.\n", len(got.Unanswered), strings.Join(got.Unanswered, ", "))
	}
}
