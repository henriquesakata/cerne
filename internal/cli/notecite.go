package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// noteCiteShown is how many citations of each kind are listed (F-0725 crit. 5).
const noteCiteShown = 10

func isDryRun(cmd *cobra.Command) bool {
	dry, _ := cmd.Flags().GetBool("dry-run")
	return dry
}

func printDryRun(w io.Writer, c app.NoteCitations, successor, folder string) {
	fmt.Fprintln(w, "Dry run: nothing written.")
	printNoteCitations(w, c, successor, folder)
}

// citeFolder is the project's folder when the output has to name it: a folder
// of its repository, or a project found from elsewhere (CERNE_ROOT, a linked
// worktree's main checkout).
func citeFolder(c app.NoteCitations, startDir string) string {
	if c.Subfolder || !project.FoundByWalk(startDir) {
		return c.Project
	}
	return ""
}

// printNoteCitations says who still cites the notes that left; successor names
// what takes their place, "" when nothing does. folder, when not "", names the
// folder whose files were read, for one that is not the repository's top.
func printNoteCitations(w io.Writer, c app.NoteCitations, successor, folder string) {
	ids := strings.Join(c.IDs, ", ")
	files := "versioned files"
	if folder != "" {
		files += " under " + folder
	}
	if len(c.Code)+len(c.Docs) == 0 && !c.CodeUnread && !c.DocsUnread {
		fmt.Fprintf(w, "Nothing cites %s in the %s, in live cards, decisions, notes, runbooks, references, research or caveats (HTML comments, ideas and pendings aside), or in any errata.\n", ids, files)
		return
	}
	if successor == "" {
		fmt.Fprintln(w, "Citations (no successor: each citation goes away or gets another explanation):")
	} else {
		fmt.Fprintf(w, "Citations (%s takes the place):\n", successor)
	}
	// Both commands name their folder, so they run from anywhere.
	grep := func(dir string, paths ...string) string {
		cmd := "git -C " + app.QuoteArg(dir) + " grep -n -i -E -e " + app.QuoteArg(app.NoteCitePattern(c.IDs)) + " --"
		for _, p := range paths {
			if strings.HasPrefix(p, ":") {
				p = app.QuoteArg(p)
			}
			cmd += " " + p
		}
		return cmd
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
	list("In the "+files, "Nothing in the "+files+" cites", c.Code, c.CodeUnread,
		grep(c.Project, append([]string{"."}, app.NoteCiteExcluded(c.Project)...)...))
	list("In live cards, decisions, notes, runbooks, references, research, caveats, and errata", "No live card, decision, note, runbook, reference, research or caveat (HTML comments, ideas and pendings aside), and no errata, cites", c.Docs, c.DocsUnread,
		grep(c.Backend, "content", "entities"))
}
