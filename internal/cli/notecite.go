package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

// noteCiteShown is how many citations of each kind are listed (F-0725 crit. 5).
const noteCiteShown = 10

func isDryRun(cmd *cobra.Command) bool {
	dry, _ := cmd.Flags().GetBool("dry-run")
	return dry
}

func printDryRun(w io.Writer, c app.NoteCitations, successor string) {
	fmt.Fprintln(w, "Dry run: nothing written.")
	printNoteCitations(w, c, successor)
}

// printNoteCitations says who still cites the notes that left; successor names
// what takes their place, "" when nothing does.
func printNoteCitations(w io.Writer, c app.NoteCitations, successor string) {
	ids := strings.Join(c.IDs, ", ")
	if len(c.Code)+len(c.Docs) == 0 && !c.CodeUnread && !c.DocsUnread {
		fmt.Fprintf(w, "Nothing in the versioned files or the live documents cites %s.\n", ids)
		return
	}
	if successor == "" {
		fmt.Fprintln(w, "Citations (no successor: each citation goes away or gets another explanation):")
	} else {
		fmt.Fprintf(w, "Citations (%s takes the place):\n", successor)
	}
	grep := "git grep -n -w -F -e " + strings.Join(c.IDs, " -e ") + " -- . ':(exclude).docs'"
	var searches []string
	for _, id := range c.IDs {
		searches = append(searches, "cerne search "+id+" --limit 100")
	}
	list := func(kind, none string, cites []app.NoteCite, unread bool, all string) {
		switch {
		case unread:
			fmt.Fprintf(w, "  %s: not read, so they may cite it. Check with: %s\n", kind, all)
		case len(cites) == 0:
			fmt.Fprintf(w, "  %s %s.\n", none, ids)
		default:
			fmt.Fprintf(w, "  %s (%d):\n", kind, len(cites))
			for _, cite := range cites[:min(len(cites), noteCiteShown)] {
				fmt.Fprintf(w, "    %s  %s\n", cite.Where, strings.Join(cite.IDs, ", "))
			}
			if rest := len(cites) - noteCiteShown; rest > 0 {
				fmt.Fprintf(w, "    %d more: %s\n", rest, all)
			}
		}
	}
	list("In the code", "No versioned file cites", c.Code, c.CodeUnread, grep)
	list("In live documents", "No live document cites", c.Docs, c.DocsUnread, strings.Join(searches, " ; "))
}
