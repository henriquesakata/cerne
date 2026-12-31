package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
)

// printSpecNotes is what the approve check says about the spec besides the
// impediments: its level and its review.
func printSpecNotes(w io.Writer, ctx projCtx, id string) {
	printLightLevel(w, ctx, id)
	printSpecReview(w, ctx, id)
}

// printSpecReview is the check's "Spec review:" line (F-0785); nothing where
// the review does not show.
func printSpecReview(w io.Writer, ctx projCtx, id string) {
	r := app.SpecReviewOf(ctx.repoDir, ctx.projDir, id)
	if r == nil {
		return
	}
	if r.State == app.ReviewNone {
		ask := app.AnnounceAsk(app.KindSpecReview, id) + ", then run a fresh-context spec critic and record it"
		if wait := app.SpecReadWait(ctx.repoDir, id); wait != "" {
			ask = wait + ", then record it"
		}
		fmt.Fprintf(w, "Spec review: none recorded — %s: %s (how: cerne guide \"spec review\")\n", ask, app.AnswerCommand(app.KindSpecReview, id))
		return
	}
	round := "undated round"
	if r.At != nil {
		round = "round of " + r.At.UTC().Format("2006-01-02T15:04Z")
	}
	if r.Screen {
		round += " by the screen critics"
	}
	verdict := "no verdict"
	if r.Verdict != "" {
		verdict = "verdict " + strings.ReplaceAll(r.Verdict, "-", " ")
	}
	text := map[string]string{
		app.ReviewSame:    "same text",
		app.ReviewChanged: "the spec changed after it",
		app.ReviewUnknown: "cannot tell whether the spec changed",
	}[r.State]
	fmt.Fprintf(w, "Spec review: %s, %s; %s\n", round, verdict, text)
}
