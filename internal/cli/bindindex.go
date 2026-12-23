package cli

import (
	"fmt"
	"io"
	"path/filepath"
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
// context, each with why it appeared, then the count of the rest; never a
// body) and the package command. A work start or a take passes its W- id: the
// last line then names the created work too, so `… | tail -1` keeps binding
// (runHookBindWork's workCreatedRe). Fail-open: an index it cannot build
// prints nothing.
func printTaskIndex(w io.Writer, projDir, repoDir, id, work string, command bool) {
	items, err := app.TaskIndex(repoDir, id)
	if err != nil {
		return
	}
	if len(items) == 0 {
		app.RecordNoteCut(filepath.Dir(repoDir), time.Now(), id, app.ClaudeSession(), 0, nil) // F-0721
		fmt.Fprintf(w, "No note informs %s by a link, a cited path or a shared component.\n", id)
	} else if sess, cache := app.ClaudeSession(), filepath.Dir(repoDir); command && len(app.BindShownNotes(cache, sess, id)) > 0 {
		// F-0700 crit. 5: the same command binding point again in the session.
		fmt.Fprintf(w, "Notes already shown for %s in this session: %s (the list: cerne context %s)\n", id, strings.Join(app.BindShownNotes(cache, sess, id), ", "), id)
	} else {
		items, left, why := cutList(cache, repoDir, id, items, time.Now()) // F-0717
		if len(items) > 0 {
			fmt.Fprintf(w, "Notes that inform %s (by a link, a cited path or a shared component; a body: cerne show <id>):\n", id)
		}
		use := app.NoteUseByContext(cache)
		items = app.OrderByUse(items, func(it app.ContextItem) app.NoteContext {
			_, c := indexReason(it, id)
			return app.NoteContext{Note: it.ID, Context: c}
		}, use)
		shown := items[:min(len(items), project.NoteSuggestMax(projDir))]
		contexts := map[string]string{}
		for _, it := range shown {
			reason, c := indexReason(it, id)
			contexts[it.ID] = c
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
		recordContextDeliveries(nil, repoDir, id, shown, contexts)
		if command && sess != "" {
			ids := make([]string, len(shown))
			for i, it := range shown {
				ids[i] = it.ID
			}
			_ = app.MarkBindNotesShown(cache, sess, id, ids)
		}
		var cut []string
		for _, it := range items[len(shown):] {
			cut = append(cut, it.ID)
		}
		app.RecordNoteCut(cache, time.Now(), id, sess, len(shown), cut) // F-0721
		if rest := len(cut); rest > 0 {
			fmt.Fprintf(w, "  and %d more: cerne context %s\n", rest, id)
		}
		if len(left) > 0 {
			fmt.Fprintf(w, "Left out (they did not serve %s): %s. All of them: cerne context %s\n", why, namedIDs(left), id)
		}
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

// leftOutIDs caps the ids the left-out line names.
const leftOutIDs = 10

// cutList drops from a binding point's list what did not serve the card's epic
// or the cards that got it in the same context; left is what it dropped, in
// list order, and why names whom it did not serve.
func cutList(cache, repoDir, id string, items []app.ContextItem, now time.Time) (kept []app.ContextItem, left []string, why string) {
	contexts := map[string]string{}
	for _, it := range items {
		_, contexts[domain.CanonicalID(it.ID)] = indexReason(it, id)
	}
	cut, epic := app.NoteCut(cache, repoDir, id, contexts, now)
	var groups app.NoteRejection
	for _, it := range items {
		if r, out := cut[domain.CanonicalID(it.ID)]; out {
			left = append(left, it.ID)
			groups.Epic, groups.Context = groups.Epic || r.Epic, groups.Context || r.Context
		} else {
			kept = append(kept, it)
		}
	}
	switch {
	case !groups.Context:
		why = "the delivered cards of epic " + epic
	case !groups.Epic:
		why = "the delivered cards that got them in the same context"
	default:
		why = "the delivered cards of epic " + epic + " or those that got them in the same context"
	}
	return kept, left, why
}

// namedIDs is the first leftOutIDs of ids, and how many it does not name.
func namedIDs(ids []string) string {
	n := min(len(ids), leftOutIDs)
	out := strings.Join(ids[:n], ", ")
	if len(ids) > n {
		out += fmt.Sprintf(" and %d more", len(ids)-n)
	}
	return out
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
