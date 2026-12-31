package cli

import (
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
	cmd.Flags().String("reason", "", "why the card waits, up to 500 characters; an agent asks the person and never makes one up")
	cmd.Flags().String("until", "", "target date of the wait, YYYY-MM-DD")
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		if agentAsks() && strings.HasSuffix(err.Error(), "--reason") {
			return fmt.Errorf("%w (%w)", app.AskReason(), err)
		}
		return err
	})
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
		out[i] = onHoldMark{f, app.HoldState(gate, f)}
	}
	return out
}

// heldOnly keeps the cards on hold, for feature list --hold.
func heldOnly(cmd *cobra.Command, gate string, features []store.Feature) []store.Feature {
	if on, _ := cmd.Flags().GetBool("hold"); !on {
		return features
	}
	return slices.DeleteFunc(features, func(f store.Feature) bool { return app.HoldState(gate, f) == "" })
}

// takeHeld moves the cards on hold out of the queue's candidates (crit. 11),
// and words the groups that ask a person under the spec review.
func takeHeld(ctx projCtx, q *nextJSON) {
	gate := ctx.cfg.Gates.ApproveGate()
	for i := range q.Groups {
		g := &q.Groups[i]
		if g.Queue != "candidates" && g.Queue != "awaiting_reapproval" {
			continue
		}
		g.Features = slices.DeleteFunc(g.Features, func(f nextFeature) bool {
			state := app.HoldState(gate, f.Feature)
			if state != "" {
				q.OnHold = append(q.OnHold, onHoldMark{f.Feature, state})
			}
			return state != ""
		})
		if gate == project.GateReview {
			g.Action = "write the spec and follow 'cerne next <id>': under gates.approve = review the spec review approves a card a person asked for"
		}
	}
	q.Groups = slices.DeleteFunc(q.Groups, func(g nextGroupJSON) bool { return len(g.Features) == 0 })
}

// recordedReview prints what cerne spec review did.
func recordedReview(w io.Writer, ctx projCtx, id, verdict string, res app.SpecReviewResult) {
	fmt.Fprintf(w, "%s: spec review recorded, verdict %s (content/artifacts/%s/%s)\n", id, verdict, id, res.File)
	printReviewOutcome(w, ctx, id, res.Approved, res.Missing, res.Cascade)
}

// printOnHold is the one line of the cards on hold in cerne next (F-0810).
func printOnHold(w io.Writer, n int) bool {
	if n == 0 {
		return false
	}
	fmt.Fprintf(w, "ON HOLD (%d) — waiting for a person to release them; list them: cerne feature list --hold\n\n", n)
	return true
}
