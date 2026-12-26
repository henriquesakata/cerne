package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// enforceMarks reads the marks of the checkout as they are now (F-0754); code
// that cannot be read shows none.
func enforceMarks(ctx projCtx) []lint.EnforceMark {
	marks, _ := app.EnforceMarks(filepath.Dir(ctx.repoDir), ctx.projDir, true)
	return marks
}

// enforceLine is a check in one line: its file, when it fails and how it stands.
func enforceLine(e app.Enforcement) string {
	line := fmt.Sprintf("%s:%d (%s)", e.File, e.Line, e.When())
	k := e.Check
	if k == nil {
		if e.State != "" {
			line += ", not checked by another agent yet"
		}
		return line
	}
	who := k.By
	if k.Model != "" {
		who = k.Model + " (" + k.By + ")"
	}
	on := k.At.Format(time.DateOnly) + " by " + who
	switch e.State {
	case app.EnforceChecked:
		line += ", checked on " + on
	case app.EnforcePassed:
		line += ", an attempt went through on " + on
	default:
		line += ", changed since the check of " + on
	}
	if k.MarkAuthor == store.MarkAuthorUnknown {
		line += ", author of the mark unknown"
	}
	return line
}

// writeEnforcements prints the checks of a note or decision, each with what who
// checked it tried.
func writeEnforcements(w io.Writer, on []app.Enforcement) {
	for _, e := range on {
		fmt.Fprintf(w, "enforced by: %s\n", enforceLine(e))
		if e.Check == nil {
			continue
		}
		for _, a := range e.Check.Attempts {
			how := "went through"
			if a.Caught {
				how = "caught"
			}
			fmt.Fprintf(w, "  %s: %s — %s\n", how, flatTitle(a.Tried), flatTitle(a.Command))
		}
	}
}

// printCompleteEnforces lists the marks the delivery of the checkout created,
// changed or removed, against the default branch, and how each stands. Silent
// without any and on any failure: it never decides the exit.
func printCompleteEnforces(w io.Writer, ctx projCtx) {
	d, err := gauntlet.ReadDelivery(ctx.projDir, ctx.cfg.PinBranch)
	if err != nil {
		return
	}
	changes, err := app.EnforceChanges(filepath.Dir(ctx.repoDir), ctx.projDir, d.Base)
	if err != nil || len(changes) == 0 {
		return
	}
	fmt.Fprintf(w, "Checks marked '%s' that this delivery touched:\n", lint.EnforceMarkWord)
	for _, c := range changes {
		if c.What == "removed" {
			fmt.Fprintf(w, "  removed %s from %s\n", c.ID, c.File)
			continue
		}
		e := app.Enforcements(ctx.repoDir, ctx.projDir, c.ID, []lint.EnforceMark{c.EnforceMark})[0]
		fmt.Fprintf(w, "  %s %s in %s\n", c.What, c.ID, enforceLine(e))
		if e.State != "" && e.State != app.EnforceChecked {
			fmt.Fprintf(w, "    hand the request to another agent: cerne note check %s\n", c.ID)
		}
	}
}
