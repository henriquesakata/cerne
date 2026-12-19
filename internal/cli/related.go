package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// relatedTitleRunes is how much of an item's title the block shows.
const relatedTitleRunes = 80

// printRelated lists the candidate ideas and pendings closest by words to the
// card f just born (F-0647), each with the command that links it: it only
// suggests; the agent shows the human the ones about the same problem and
// links what they confirm. text is the comparison text, except
// the ids a promotion already linked. It prints nothing when no item is
// close, and a failing search never fails the creation. It reports whether a
// block was printed, which the Next step reads. After the ideas block it
// prints the exclusions earlier features left out on purpose (F-0671).
func printRelated(w io.Writer, ctx projCtx, f store.Feature, text string, except []string) relatedShown {
	if inChat() {
		return relatedShown{} // the Backlog chat never carries ideas in (F-0312 crit. 9)
	}
	return relatedShown{printCandidates(w, ctx, f.ID, text, except), printExclusions(w, ctx, f.ID, text)}
}

// relatedShown tells the Next step which blocks the birth printed.
type relatedShown struct{ ideas, leftOut bool }

// leftOutItemRunes is how much of an exclusion the block shows.
const leftOutItemRunes = 160

// printExclusions lists the out-of-scope items of earlier features closest by
// words to the card f just born (F-0671); it reports whether it printed any.
func printExclusions(w io.Writer, ctx projCtx, cardID, text string) bool {
	items, err := app.LeftOutNear(ctx.repoDir, text, []string{cardID})
	if err != nil {
		fmt.Fprintf(w, "Left out on purpose by earlier features: unavailable (%v)\n", err)
		return false
	}
	if len(items) == 0 {
		return false
	}
	fmt.Fprintln(w, "Left out on purpose by earlier features (closest by words; read before scoping):")
	for _, it := range items {
		t := []rune(it.Text)
		if len(t) > leftOutItemRunes {
			t = append(t[:leftOutItemRunes], '…')
		}
		fmt.Fprintf(w, "  %s  %s: %s  → cerne show %s --doc spec\n", it.FeatureID, it.FeatureTitle, string(t), it.FeatureID)
	}
	return true
}

// printCandidates lists the closest ideas, pendings and researches; cardID ""
// is the spec check before the card exists (F-0673): the link commands become
// --link advice for the feature new.
func printCandidates(w io.Writer, ctx projCtx, cardID, text string, except []string) bool {
	items, err := app.RelatedToCard(ctx.repoDir, text, except)
	if err != nil {
		fmt.Fprintf(w, "Candidate ideas and pendings: unavailable (%v)\n", err)
		return false
	}
	if len(items) == 0 {
		return false
	}
	fmt.Fprintln(w, "Candidate ideas and pendings (closest by words; not linked):")
	paid := false
	for _, it := range items {
		title := []rune(it.Title)
		if len(title) > relatedTitleRunes {
			title = append(title[:relatedTitleRunes], '…')
		}
		from := ""
		if it.From != "" {
			from = " (from " + it.From + ")"
		}
		cmd := fmt.Sprintf("cerne %s link %s %s", it.Kind, it.ID, cardID)
		switch {
		case it.Kind == "research":
			cmd = "cerne show " + it.ID
		case cardID == "":
			cmd = "add --link " + it.ID + " to the feature new"
		}
		fmt.Fprintf(w, "  %s  %-7s  %s%s  → %s\n", it.ID, it.Kind, string(title), from, cmd)
		paid = paid || it.Kind == "pending"
	}
	if paid {
		card := "the new card"
		if cardID != "" {
			card = cardID
		}
		fmt.Fprintf(w, "  A linked pending is paid by %s: its complete refuses a result that does not cite it, and its accept resolves it.\n", card)
	}
	return true
}

// printLinked confirms the ids a creation linked at birth (--link).
func printLinked(w io.Writer, links string) {
	if ids := splitInforms(links); len(ids) > 0 {
		fmt.Fprintf(w, "Linked at birth: %s\n", strings.Join(ids, ", "))
	}
}
