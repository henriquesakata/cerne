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

// printRelated lists the active ideas and open pendings related to the card f
// just born (F-0647), each with the command that links it: it only suggests,
// the human decides what the card carries. text is the comparison text, except
// the ids a promotion already linked. It prints nothing when no item is
// related, and a failing search never fails the creation. It reports whether a
// block was printed, which the Next step reads.
func printRelated(w io.Writer, ctx projCtx, f store.Feature, text string, except []string) bool {
	if inChat() {
		return false // the Backlog chat never carries ideas in (F-0312 crit. 9)
	}
	items, more, err := app.RelatedToCard(ctx.repoDir, f.Title, text, except)
	if err != nil {
		fmt.Fprintf(w, "Related ideas and pendings: unavailable (%v)\n", err)
		return false
	}
	if len(items) == 0 {
		return false
	}
	fmt.Fprintln(w, "Related ideas and pendings (not linked):")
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
	if more > 0 {
		fmt.Fprintf(w, "  … and %d more\n", more)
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
