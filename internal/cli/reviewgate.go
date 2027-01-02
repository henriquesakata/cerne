package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The CLI side of the spec review as the approval and of the hold (F-0810).

const holdFlagHelp = "the card is born on hold: it waits in candidate until a person releases it (when they asked for it later, or only for the Backlog)"

func addHoldFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("hold", false, holdFlagHelp)
	addHoldTextFlags(cmd)
}

// errChatHold refuses the release in the Backlog chat (crit. 15).
var errChatHold = fmt.Errorf("%w: releasing a card from its hold is a person's act — they do it on the card's page or with 'cerne feature set <id> --hold off' in their terminal", app.ErrHumanGate)

// addHoldTextFlags registers the why and until when of a mark (F-0811). A
// --reason with no value is answered to an agent like an empty one.
func addHoldTextFlags(cmd *cobra.Command) {
	cmd.Flags().Var(new(reasonFlag), "reason", "why the card waits, up to 500 characters; an agent asks the person and never makes one up")
	cmd.Flags().String("until", "", "target date of the wait, YYYY-MM-DD")
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		if agentAsks() && (strings.HasSuffix(err.Error(), "--reason") || errors.Is(err, errNoReasonValue)) {
			return fmt.Errorf("%w (%w)", app.AskReason(), err)
		}
		return err
	})
}

var errNoReasonValue = fmt.Errorf("%w: --reason has no value, only the flag after it", app.ErrHoldInput)

// reasonFlag refuses the flag that a --reason with no value takes as its text.
type reasonFlag string

func (r *reasonFlag) String() string { return string(*r) }
func (r *reasonFlag) Type() string   { return "string" }
func (r *reasonFlag) Set(s string) error {
	if strings.HasPrefix(s, "--") {
		return errNoReasonValue
	}
	*r = reasonFlag(s)
	return nil
}

// agentAsks reports a mark written by an agent: its shell, or the Backlog chat.
func agentAsks() bool { return app.AgentEnv() || inChat() }

// holdAsk is what the command line asks of the mark; a flag not passed keeps.
func holdAsk(cmd *cobra.Command, on bool, quote string) app.HoldAsk {
	passed := func(name string) *string {
		if !cmd.Flags().Changed(name) {
			return nil
		}
		v, _ := cmd.Flags().GetString(name)
		return &v
	}
	return app.HoldAsk{On: on, Reason: passed("reason"), Until: passed("until"), Quote: quote, Agent: agentAsks()}
}

// runSetHold is 'cerne feature set <id> --hold on|off'.
func runSetHold(cmd *cobra.Command, dir, id, hold, quote string) error {
	if !cmd.Flags().Changed("hold") {
		return fmt.Errorf("%w: --reason and --until go with a mark — pass --hold on", app.ErrHoldInput)
	}
	if hold != "on" && hold != "off" {
		return fmt.Errorf("%w: --hold takes on or off, got %q", app.ErrHold, hold)
	}
	on := hold == "on"
	if !on && inChat() {
		return errChatHold
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	res, err := app.SetFeatureHold(ctx.repoDir, ctx.projDir, id, holdAsk(cmd, on, quote))
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if on {
		if res.Feature.State == domain.StateCandidate {
			fmt.Fprintf(out, "%s is on hold: it waits in candidate until a person releases it.\n", res.Feature.ID)
		} else {
			fmt.Fprintf(out, "%s is on hold: marked as waiting, it stays %s.\n", res.Feature.ID, res.Feature.State)
		}
		return nil
	}
	fmt.Fprintf(out, "%s released.\n", res.Feature.ID)
	printReviewOutcome(out, ctx, res.Feature.ID, res.Approved, res.Missing, res.Cascade)
	return nil
}

// printReviewOutcome says what a round or a release did to the approval: the
// next step of an approved card, or every condition it still lacks.
func printReviewOutcome(w io.Writer, ctx projCtx, id string, approved bool, missing []app.ApproveImpediment, cascade []string) {
	if approved {
		fmt.Fprintf(w, "%s approved by the spec review.\n", id)
		for _, line := range cascade {
			fmt.Fprintln(w, line)
		}
		if st, err := cardNextStep(ctx, id); err == nil {
			fmt.Fprintf(w, "next: %s\n", st.Step)
			if st.Command != "" {
				fmt.Fprintf(w, "run: %s\n", st.Command)
			}
		}
		return
	}
	if len(missing) == 0 {
		return
	}
	fmt.Fprintf(w, "%s stays in candidate — missing:\n  - %s\n", id, strings.Join(app.MissingLines(missing), "\n  - "))
}

// reviewSpeaks reports a card whose ending line is its next step: one the spec
// review decides, or one on hold.
func reviewSpeaks(ctx projCtx, id string) bool {
	f, err := store.LoadFeature(ctx.repoDir, domain.CanonicalID(id))
	if err != nil {
		return false
	}
	gate := ctx.cfg.Gates.ApproveGate()
	return app.HoldState(gate, f) != "" || gate == project.GateReview && !domain.IsBugID(f.ID)
}

// printReviewNext ends approve --check and a card's birth with the step of
// cerne next, and reports whether it did.
func printReviewNext(w io.Writer, ctx projCtx, id, label, run string) (app.Step, bool) {
	if !reviewSpeaks(ctx, id) {
		return app.Step{}, false
	}
	st, err := cardNextStep(ctx, id)
	if err != nil {
		return st, false
	}
	fmt.Fprintf(w, "%s%s\n", label, st.Step)
	if st.Command != "" {
		fmt.Fprintf(w, "%s%s\n", run, st.Command)
	}
	return st, true
}

// chatReviewStep is the Backlog chat's step on a card the review would
// approve: it records no round, so a person approves (crit. 15).
func chatReviewStep(ctx projCtx, id string, st app.Step) app.Step {
	if !inChat() || ctx.cfg.Gates.ApproveGate() != project.GateReview || domain.IsBugID(id) {
		return st
	}
	f, err := store.LoadFeature(ctx.repoDir, id)
	if err != nil {
		return st
	}
	if stale, _, _ := lint.SpecChangedAfterApproval(ctx.repoDir, f); !stale && f.State != domain.StateCandidate {
		return st
	}
	return app.Step{State: st.State, Actor: app.ActorHuman, Step: "a human runs 'cerne feature approve " + f.ID + "'"}
}

// onHoldMark is a card as --json lists it, with its hold under the resolved
// key: "marked", "unsaid" or omitted.
type onHoldMark struct {
	store.Feature
	OnHold string `json:"on_hold,omitempty"`
}

func markHolds(gate string, features []store.Feature) []onHoldMark {
	out := make([]onHoldMark, len(features))
	for i, f := range features {
		out[i] = onHoldMark{f, app.QueueHold(gate, f)}
	}
	return out
}

// heldOnly keeps the cards on hold, for feature list --hold.
func heldOnly(cmd *cobra.Command, gate string, features []store.Feature) []store.Feature {
	if on, _ := cmd.Flags().GetBool("hold"); !on {
		return features
	}
	return slices.DeleteFunc(features, func(f store.Feature) bool { return app.QueueHold(gate, f) == "" })
}

// takeHeld moves the cards on hold out of the queue (crit. 11), and words the
// groups that ask a person under the spec review. A marked card whose date
// passed stays in its group: somebody decides (F-0811).
func takeHeld(ctx projCtx, q *nextJSON) {
	gate := ctx.cfg.Gates.ApproveGate()
	for i := range q.Groups {
		g := &q.Groups[i]
		g.Features = slices.DeleteFunc(g.Features, func(f nextFeature) bool {
			state := app.QueueHold(gate, f.Feature)
			if state == "" || app.MarkOverdue(f.Feature) {
				return false
			}
			q.OnHold = append(q.OnHold, onHoldMark{f.Feature, state})
			return true
		})
		if gate == project.GateReview && (g.Queue == "candidates" || g.Queue == "awaiting_reapproval") {
			g.Action = "write the spec and follow 'cerne next <id>': under gates.approve = review the spec review approves a card a person asked for, when its change can be undone and is not structural"
		}
	}
	q.Groups = slices.DeleteFunc(q.Groups, func(g nextGroupJSON) bool { return len(g.Features) == 0 })
	// The nearest date first, then the cards marked the longest.
	slices.SortStableFunc(q.OnHold, func(a, b onHoldMark) int {
		var x, y store.Hold
		if a.Hold != nil {
			x = *a.Hold
		}
		if b.Hold != nil {
			y = *b.Hold
		}
		if (x.Until == "") != (y.Until == "") {
			if x.Until == "" {
				return 1
			}
			return -1
		}
		return cmp.Or(strings.Compare(x.Until, y.Until), x.At.Compare(y.At))
	})
}

// nextWaiting is a card whose next move is a person's (F-0831).
type nextWaiting struct {
	store.Feature
	Turn          app.Turn `json:"turn"` // nested: a card has its own reason field
	ApprovalStale bool     `json:"approval_stale"`
}

// takeWaiting moves the cards that wait for a person out of the groups an
// agent takes work from. It returns the event log it read for the rest of the
// queue.
func takeWaiting(ctx projCtx, q *nextJSON, features []store.Feature) ([]domain.Event, error) {
	events, eventsErr := store.ReadEvents(ctx.repoDir)
	turns := app.PersonTurns(ctx.repoDir, ctx.projDir, features, events)
	for i := range q.Groups {
		g := &q.Groups[i]
		if g.Queue != "candidates" && g.Queue != "awaiting_reapproval" {
			continue
		}
		g.Features = slices.DeleteFunc(g.Features, func(f nextFeature) bool {
			turn, ok := turns[f.ID]
			if ok {
				q.WaitingForYou = append(q.WaitingForYou, nextWaiting{f.Feature, turn, f.ApprovalStale})
			}
			return ok
		})
	}
	q.Groups = slices.DeleteFunc(q.Groups, func(g nextGroupJSON) bool { return len(g.Features) == 0 })
	slices.SortFunc(q.WaitingForYou, func(a, b nextWaiting) int { return strings.Compare(a.ID, b.ID) })
	return events, eventsErr
}

// personTurn is the turn of card id, for the next <id> whose step is the
// agent's (F-0831); nil when it has none, or it cannot be read.
func personTurn(ctx projCtx, id string) *app.Turn {
	// The card and those above it: the rest of the board does not change its turn.
	var features []store.Feature
	seen := map[string]bool{}
	for at := id; at != "" && !seen[at]; {
		f, err := store.LoadFeature(ctx.repoDir, at)
		if err != nil {
			break
		}
		features, seen[at], at = append(features, f), true, f.Parent
	}
	events, err := store.ReadEvents(ctx.repoDir)
	if err != nil {
		return nil
	}
	if t, ok := app.PersonTurns(ctx.repoDir, ctx.projDir, features, events)[id]; ok {
		return &t
	}
	return nil
}

// printWaiting is the WAITING FOR YOU group.
func printWaiting(w io.Writer, cards []nextWaiting) bool {
	if len(cards) == 0 {
		return false
	}
	fmt.Fprintf(w, "WAITING FOR YOU (%d) — only a person moves these: tell them\n", len(cards))
	for _, c := range cards {
		fmt.Fprintf(w, "  %s  %s\n    %s\n", c.ID, c.Title, c.Turn.Text())
		switch cmds := c.Turn.Commands; len(cmds) {
		case 0:
		case 1:
			fmt.Fprintf(w, "    run: %s\n", cmds[0])
		default:
			fmt.Fprintf(w, "    run: '%s'\n", strings.Join(cmds, "' or '"))
		}
	}
	fmt.Fprintln(w)
	return true
}

// waitsInColumn reports a state whose card shows what it waits for.
func waitsInColumn(s domain.FeatureState) bool {
	return s == domain.StateCandidate || s == domain.StateApproved || s == domain.StateInDevelopment
}

// warnMarked tells whoever starts a marked card why it waited, and how to take
// the mark off; the start goes on (F-0811).
func warnMarked(w io.Writer, ctx projCtx, id string) {
	f, err := store.LoadFeature(ctx.repoDir, id)
	if err != nil || !app.Marked(f) {
		return
	}
	off := "cerne feature set " + id + " --hold off"
	if agentAsks() && app.HoldForPerson(*f.Hold) {
		off += " --on-behalf \"<the person's words>\" (once they said so; never invent a quote)"
	}
	fmt.Fprintf(w, "warning: %s is on hold — %s\nif it no longer waits: %s\n", id, app.MarkLine(f), off)
}

// queueHolds is who holds each of cards and the handoff each card waits for;
// both fail open: a missing line is not worth a failed next (F-0650, F-0811).
func queueHolds(repoDir string, cards []string) (map[string][]app.Holder, map[string]app.CardHandoff) {
	holders, _ := app.CardHolders(repoDir, cards...)
	handoffs, _ := app.CardHandoffs(repoDir)
	return holders, handoffs
}

// printCardWaits is what a card of the queue waits for, under its line.
func printCardWaits(w io.Writer, f nextFeature) {
	if app.MarkOverdue(f.Feature) {
		fmt.Fprintln(w, "    hold date passed: "+app.MarkReason(f.Feature))
	}
	writeHolders(w, "    ", f.Holders, f.Handoff)
}

// writeHolders is who holds a card, then the handoff no holder line names.
func writeHolders(w io.Writer, indent string, holders []app.Holder, handoff *app.CardHandoff) {
	for _, h := range holders {
		fmt.Fprintln(w, indent+"held by "+h.Line())
	}
	if handoff != nil {
		fmt.Fprintln(w, indent+handoff.Line())
	}
}

// unnamedHandoff is h unless a holder line already names it.
func unnamedHandoff(h app.CardHandoff, holders []app.Holder) *app.CardHandoff {
	if h.ID == "" || slices.ContainsFunc(holders, func(o app.Holder) bool { return o.Handoff == h.ID }) {
		return nil
	}
	return &h
}

// recordedReview prints what cerne spec review did.
func recordedReview(w io.Writer, ctx projCtx, id, verdict string, res app.SpecReviewResult) {
	fmt.Fprintf(w, "%s: spec review recorded, verdict %s (content/artifacts/%s/%s)\n", id, verdict, id, res.File)
	printReviewOutcome(w, ctx, id, res.Approved, res.Missing, res.Cascade)
}

// nextHoldCap is how many marked cards cerne next lists under ON HOLD.
const nextHoldCap = 5

// printOnHold is the ON HOLD line of n cards (F-0810), with up to five of the
// marked ones under it (F-0811).
func printOnHold(w io.Writer, n int, cards []onHoldMark) bool {
	if n == 0 {
		return false
	}
	fmt.Fprintf(w, "ON HOLD (%d) — waiting; list them: cerne feature list --hold\n", n)
	shown := 0
	for _, c := range cards {
		if c.OnHold != app.HoldMarked || shown == nextHoldCap {
			continue
		}
		shown++
		fmt.Fprintf(w, "  %s  %s  %s\n", c.ID, cmp.Or(c.Hold.Until, "no date"), app.MarkReason(c.Feature))
	}
	fmt.Fprintln(w)
	return true
}
