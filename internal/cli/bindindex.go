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
	"github.com/henriquesakata/cerne/internal/project"
)

// printTaskIndex ends a binding point — feature start, work start --ref,
// handoff take, a subagent's start — with the notes that inform task id (rings
// a to c of the package: the top notes.suggest_max by measured use in their
// context, each with why it appeared, then the count of the rest, after the
// rules of every card, which the top does not count; never a
// body) and the package command. A work start or a take passes its W- id: the
// last line then names the created work too, so `… | tail -1` keeps binding
// (runHookBindWork's workCreatedRe). Fail-open: an index it cannot build
// prints nothing.
// cards are the ones the work cites: a note about the subject of any of them
// is not held back (F-0816).
func printTaskIndex(w io.Writer, projDir, repoDir, id, work string, command bool, cards ...string) {
	items, err := app.TaskIndex(repoDir, id, app.CoveredNotes(filepath.Dir(repoDir), repoDir, projDir, nil, true))
	if err != nil {
		return
	}
	cache, sess := filepath.Dir(repoDir), app.ClaudeSession()
	var already []string
	if command && len(items) > 0 {
		already = app.BindShownNotes(cache, sess, id)
	}
	if len(already) > 0 { // F-0700 crit. 5: the same command binding point again in the session.
		fmt.Fprintf(w, "Notes already shown for %s in this session: %s (the list: cerne context %s)\n", id, strings.Join(already, ", "), id)
	} else {
		printIndexNotes(w, projDir, repoDir, id, items, command, cards)
	}
	if precs, err := app.TaskPrecedents(repoDir, id); err == nil && len(precs) > 0 { // F-0696
		fmt.Fprintf(w, "Precedents (delivered cards like %s; the rest: cerne context %s):\n", id, id)
		for _, p := range precs {
			fmt.Fprintln(w, "  "+p.Line())
		}
	}
	if work != "" {
		fmt.Fprintf(w, "%s created (active) — task package: cerne context %s\n", work, id)
		return
	}
	fmt.Fprintf(w, "Task package: cerne context %s\n", id)
}

// printIndexNotes prints the notes of the index of task id, and records them.
func printIndexNotes(w io.Writer, projDir, repoDir, id string, items []app.ContextItem, command bool, cards []string) {
	cache, sess := filepath.Dir(repoDir), app.ClaudeSession()
	var rules []app.ContextItem // F-0748: on top of the cap and out of the cut, never in the place of a linked note
	for _, it := range items {
		if it.Ring == "f" {
			rules = append(rules, it)
		}
	}
	items = slices.DeleteFunc(items, func(it app.ContextItem) bool { return it.Ring == "f" })
	items, left, rejected, why := cutList(cache, repoDir, id, items, cards, time.Now()) // F-0717, F-0815
	if len(rules)+len(items)+len(left)+len(rejected) == 0 {
		app.RecordNoteCut(cache, time.Now(), id, sess, 0, nil) // F-0721
		fmt.Fprintf(w, "No note informs %s by a link, a cited path or a shared component.\n", id)
		return
	}
	if len(rules)+len(items) > 0 {
		fmt.Fprintf(w, "Notes that inform %s (by a link, a cited path, a shared component or a rule of every card; a body: cerne show <id>):\n", id)
	}
	use := app.NoteUseByContext(cache)
	items = app.OrderByUse(items, func(it app.ContextItem) app.NoteContext {
		_, c := indexReason(it, id)
		return app.NoteContext{Note: it.ID, Context: c}
	}, use)
	most := min(len(items), project.NoteSuggestMax(projDir))
	shown := slices.Concat(rules, items[:most])
	printIndexLines(w, id, shown, use)
	recordContextDeliveries(nil, repoDir, id, shown, indexContexts(shown, id))
	if command && sess != "" {
		_ = app.MarkBindNotesShown(cache, sess, id, itemIDs(shown))
	}
	cut := itemIDs(items[most:])
	app.RecordNoteCut(cache, time.Now(), id, sess, len(shown), cut) // F-0721
	if rest := len(cut); rest > 0 {
		fmt.Fprintf(w, "  and %d more: cerne context %s\n", rest, id)
	}
	if len(left) > 0 {
		fmt.Fprintf(w, "Left out (they did not serve %s): %s. All of them: cerne context %s --all\n", why, app.NamedIDs(left), id)
	}
	if len(rejected) > 0 {
		fmt.Fprintf(w, "Left out (%s): %s. All of them: cerne context %s --all\n", app.RejectedWhy, app.NamedIDs(rejected), id)
	}
}

// printIndexLines prints one line per item: the note, its gist, and why it is
// here.
func printIndexLines(w io.Writer, id string, items []app.ContextItem, use map[app.NoteContext]app.ContextUse) {
	for _, it := range items {
		reason, c := indexReason(it, id)
		if u := use[app.NoteContext{Note: it.ID, Context: c}]; u.Delivered >= app.MinMeasuredDeliveries {
			reason += fmt.Sprintf("; used %d of %d here", u.Used, u.Delivered)
		}
		line := fmt.Sprintf("  [%s] %s  %s", it.Ring, it.ID, it.Title)
		if it.Unreviewed {
			line += app.UnreviewedMark // F-0622
		}
		if it.Gist != "" {
			line += " — " + it.Gist
		}
		fmt.Fprintf(w, "%s (%s)\n", line, reason)
	}
}

func itemIDs(items []app.ContextItem) []string {
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}

// indexContexts is the context the binding point gives each of its items.
func indexContexts(items []app.ContextItem, id string) map[string]string {
	out := map[string]string{}
	for _, it := range items {
		_, out[it.ID] = indexReason(it, id)
	}
	return out
}

// cutList drops from a binding point's list the notes that wait for their moment
// (F-0799), which nothing names, and what did not serve the card's epic or the
// cards that got it in the same context; left is what the latter dropped, in
// list order, and why names whom it did not serve. rejected is what left for
// being rejected (F-0815), which left does not repeat.
func cutList(cache, repoDir, id string, items []app.ContextItem, cards []string, now time.Time) (kept []app.ContextItem, left, rejected []string, why string) {
	history := app.PackNoteCut(cache, repoDir, id, indexContexts(items, id), now)
	if len(cards) > 1 {
		history.OffSubject = app.OffSubject(repoDir, itemIDs(items), func() []string { return cards }, "")
	}
	var groups app.NoteRejection
	for _, it := range items {
		if history.Waits(it) || history.OffSubject[it.ID] && it.Ring != "a" {
			continue // by the component or not, it has nothing to say to this card
		}
		if history.Rejected[it.ID] != nil {
			rejected = append(rejected, it.ID)
		} else if r, out := history.Cut[it.ID]; out {
			left = append(left, it.ID)
			groups.Epic, groups.Context = groups.Epic || r.Epic, groups.Context || r.Context
		} else {
			kept = append(kept, it)
		}
	}
	return kept, left, rejected, app.NotServedBy(groups, history.Epic)
}

// indexReason is why a ring item reached the binding point, in words, and the
// context its delivery is recorded under (F-0700): the ring (a) link, the
// ring (b) cited path, the ring (c) shared component.
func indexReason(it app.ContextItem, task string) (reason, context string) {
	switch it.Ring {
	case "b":
		if p, ok := strings.CutPrefix(it.Why, "edit:"); ok { // a declared trigger: often a glob, not a file
			return "fires on edits to " + p, "path:" + p
		}
		return "cites " + it.Why, "path:" + it.Why
	case "f":
		return "holds in every card", "always"
	case "c":
		return "shares component " + it.Why, "component:" + it.Why
	}
	return "linked to " + task, "link"
}

// recordContextDeliveries logs the notes among items as delivered by the task
// package or the binding index (F-0572), each under its context when the
// caller has one (F-0700). The cache is the parent of the clone.
// A nil cmd is a binding point, which only write commands reach; a cmd under a
// read-only MCP server records nothing (B-0115, as recordRead).
func recordContextDeliveries(cmd *cobra.Command, repoDir, task string, items []app.ContextItem, contexts map[string]string) {
	if cmd != nil {
		if _, _, ok := caller(cmd); !ok {
			return
		}
	}
	var ids []string
	for _, it := range items {
		if it.Kind == "note" {
			ids = append(ids, it.ID)
		}
	}
	if cmd != nil { // the package command: its lines are marked (F-0717)
		app.RecordPackDeliveries(filepath.Dir(repoDir), time.Now(), task, app.ClaudeSession(), ids, contexts)
		return
	}
	app.RecordContextDeliveries(filepath.Dir(repoDir), time.Now(), app.DeliveryContext, task, app.ClaudeSession(), ids, contexts)
}

// taskRef is the first feature-family id of a work's refs: the task it is for.
func taskRef(refs []string) string {
	for _, r := range refs {
		if domain.IsFeatureID(r) {
			return r
		}
	}
	return ""
}
