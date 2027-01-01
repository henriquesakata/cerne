package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The CLI side of the independent check of a bug (F-0789): the three places
// that give a candidate bug's next step, and the registration's.

// cardNextStep is app.NextStep as this caller sees it: the Backlog chat is
// denied approve and bug verify, so on a candidate bug both are a person's there.
func cardNextStep(ctx projCtx, id string) (app.Step, error) {
	st, err := app.NextStep(ctx.repoDir, ctx.projDir, id)
	if err == nil {
		st = chatReviewStep(ctx, domain.CanonicalID(id), st)
	}
	if err != nil || !st.BugApproval || !inChat() {
		return st, err
	}
	why, approve := st.CheckReason, "cerne feature approve "+domain.CanonicalID(id)
	if st.CheckAfter != "" { // B-0198: the impediment is the chat's, the check is not
		st.Step = strings.TrimSuffix(st.Step, st.CheckAfter) + "; after that a human runs '" + approve + "'"
		return st, nil
	}
	if st.Command == approve { // the key is off and gates.approve is auto
		why = st.Step
	}
	run := "'" + approve + "'"
	if st.VoteRun != "" { // F-0802: a voted bug is not only approved
		run = st.VoteRun
	}
	if why != "" {
		st.Actor, st.Command, st.Step = app.ActorHuman, "", why+": a human runs "+run
	}
	return st, nil
}

// printBugCheckNext ends the approve --check of a candidate bug with its next
// step, and reports whether it did; any other card, and a bug with the key off,
// keep the check's own ending.
func printBugCheckNext(w io.Writer, ctx projCtx, id string) bool {
	st, err := cardNextStep(ctx, id)
	if err != nil || st.State != string(domain.StateCandidate) || !st.BugApproval || !app.BugCheckOn(ctx.projDir) {
		return false
	}
	fmt.Fprintf(w, "Next: %s.\n", st.Step)
	if st.Command != "" {
		fmt.Fprintf(w, "run: %s\n", st.Command)
	}
	return true
}

// checkImpedimentsEnd closes an approve --check that lists impediments: on a
// bug the check decides its step still comes last, with the check that follows
// (B-0198) or, voted, ahead of completing the report (F-0802).
func checkImpedimentsEnd(w io.Writer, ctx projCtx, id string, n, hard int) error {
	if st, err := cardNextStep(ctx, id); err == nil && st.BugApproval {
		printBugCheckNext(w, ctx, id)
	} else {
		printReviewNext(w, ctx, id, "Next: ", "run: ")
	}
	return fmt.Errorf("%w: %s has %d (%d hard)", errCheckImpediments, id, n, hard)
}

// addCardSteps puts under each candidate of the queue whose step is not the
// group's the one cerne next <id> gives: a bug the check decides (F-0789), a
// task its parent decides (F-0804).
func addCardSteps(ctx projCtx, q *nextJSON) {
	takeHeld(ctx, q) // F-0810
	i := slices.IndexFunc(q.Groups, func(g nextGroupJSON) bool { return g.Queue == "candidates" })
	if i < 0 {
		return
	}
	bugCheck, marked := app.BugCheckOn(ctx.projDir), false
	for j, f := range q.Groups[i].Features {
		task := domain.IsTaskID(f.ID)
		if !task && !bugCheck {
			continue
		}
		st, err := cardNextStep(ctx, f.ID)
		if err != nil || (!task && !st.BugApproval) {
			continue // fail open: the group's line stands
		}
		q.Groups[i].Features[j].Next, marked = st, true
	}
	if marked {
		q.Groups[i].Action += " — a card with its own next line follows that line instead"
	}
}

// under is the lines printed below a queued card.
func (f nextFeature) under() []string {
	if f.Next.Step == "" {
		return f.Commands
	}
	lines := []string{"next: " + f.Next.Step}
	if f.Next.Command != "" {
		lines = append(lines, "run: "+f.Next.Command)
	}
	return lines
}

// printApprovalAsk ends a candidate's birth: a bug the check decides gets the
// check's step, everything else asks a person and waits (F-0426).
func printApprovalAsk(w io.Writer, ctx projCtx, f store.Feature, accepts string) {
	if st, ok := printReviewNext(w, ctx, f.ID, "  - next: ", "  - run: "); ok {
		if st.Actor == app.ActorHuman {
			fmt.Fprintln(w, waitStep(f.ID, domain.StateApproved))
		}
		return
	}
	route, _, err := app.RouteBug(ctx.repoDir, ctx.projDir, f)
	if err != nil || route != app.BugRouteCheck || inChat() {
		fmt.Fprintf(w, "  - human approve: ask a human to run 'cerne feature approve %s'%s and stop — an agent does not approve its own spec and does not implement an unapproved feature\n", f.ID, accepts)
		fmt.Fprintln(w, waitStep(f.ID, domain.StateApproved))
		return
	}
	fmt.Fprintf(w, "  - before starting the checking agent, %s\n", app.AnnounceAsk(app.KindBugCheck, f.ID))
	fmt.Fprintf(w, "  - independent check, instead of asking a person: once nothing is listed (or the check is refused at the end), start an agent with a fresh context that did not find the bug and give it the card id and the code, never your reasoning\n")
	fmt.Fprintf(w, "  - record its answer: cerne bug verify %s --verdict <confirmed|not-a-bug|unsure> --source \"<where the expected behavior is written>\" --file <report.md>\n", f.ID)
	fmt.Fprintf(w, "  - after a confirmed, fix it right away: cerne feature start %s — do not wait for a person\n", f.ID)
	fmt.Fprintln(w, `  - read first: cerne guide "check a bug an agent found"`)
	fmt.Fprintf(w, "  - cannot start another agent? ask a person to run 'cerne feature approve %s' and stop: never check your own finding\n", f.ID)
}
