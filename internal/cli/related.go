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
// block was printed, which the Next step reads.
func printRelated(w io.Writer, ctx projCtx, f store.Feature, text string, except []string) bool {
	if inChat() {
		return false // the Backlog chat never carries ideas in (F-0312 crit. 9)
	}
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
		fmt.Fprintf(w, "  %s  %-7s  %s%s  → cerne %s link %s %s\n", it.ID, it.Kind, string(title), from, it.Kind, it.ID, f.ID)
		paid = paid || it.Kind == "pending"
	}
	if paid {
		fmt.Fprintf(w, "  A linked pending is paid by %s: its complete refuses a result that does not cite it, and its accept resolves it.\n", f.ID)
	}
	return true
}

// printLinked confirms the ids a creation linked at birth (--link).
func printLinked(w io.Writer, links string) {
	if ids := splitInforms(links); len(ids) > 0 {
		fmt.Fprintf(w, "Linked at birth: %s\n", strings.Join(ids, ", "))
	}
}
