package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
)

// search over the linked bases (F-0764): one group per base, built by
// app.SearchBases; the text and the --json read the same groups.

// baseLines and basesLines cap a base's group and all of them together.
const (
	baseLines  = 3
	basesLines = 6
)

// errBaseFlag refuses, on a search of a linked base, a flag about the
// project's own documents.
var errBaseFlag = errors.New("not about a linked base")

// linkedGroups is the groups of the bases the project links; a list that
// cannot be read is said as a group of no base.
func linkedGroups(cmd *cobra.Command, bases []app.Base, notices []string, query string, perBase, total int) []app.BaseGroup {
	if len(bases) == 0 {
		var groups []app.BaseGroup
		for _, n := range notices {
			groups = append(groups, app.BaseGroup{Notice: n, Failed: true})
		}
		return groups
	}
	groups := app.SearchBases(bases, query, perBase, total)
	markFailedIndexes(cmd, bases, groups)
	return groups
}

// markFailedIndexes is app.MarkFailedIndexes, but for a read-only MCP server,
// which writes nothing (F-0530 crit. 8).
func markFailedIndexes(cmd *cobra.Command, bases []app.Base, groups []app.BaseGroup) {
	if _, _, ok := caller(cmd); ok {
		app.MarkFailedIndexes(bases, groups)
	}
}

// baseTarget is the base a search is about, when it is about one: --base, or
// a query that is an id of a linked base. "" is a search of the project.
func baseTarget(bases []app.Base, base, query string) (name string) {
	linked := func(n string) bool { return slices.ContainsFunc(bases, func(b app.Base) bool { return b.Name == n }) }
	if base != "" {
		return base
	}
	if n, id, ok := domain.SplitQualifiedID(query); ok && linked(n) && !strings.Contains(id, ":") {
		return n
	}
	return ""
}

// runSearchBase answers from one linked base alone, with no limit but an
// explicit one.
func runSearchBase(cmd *cobra.Command, repoDir string, bases []app.Base, notices []string, name, query string, limit int, asJSON, details bool) error {
	i := slices.IndexFunc(bases, func(b app.Base) bool { return b.Name == name })
	if i < 0 {
		var names []string
		for _, b := range bases {
			names = append(names, b.Name)
		}
		switch {
		case len(names) > 0:
			return fmt.Errorf("%w: %s (linked: %s)", app.ErrNoSuchBase, name, strings.Join(names, ", "))
		case len(notices) > 0:
			return errors.New(strings.Join(notices, "; "))
		}
		return fmt.Errorf("%w: %s (this project links no base)", app.ErrNoSuchBase, name)
	}
	total := -1
	if cmd.Flags().Changed("limit") {
		total = limit
	}
	groups := app.SearchBases(bases[i:i+1], query, -1, total)
	markFailedIndexes(cmd, bases, groups)
	if len(groups) == 1 && groups[0].Failed {
		return errors.New(groups[0].Notice)
	}
	ids, n := baseIDs(groups)
	recordSearch(cmd, repoDir, query, baseCovered(groups), ids, nil, details)
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Bases []baseGroupJSON `json:"bases"`
		}{append([]baseGroupJSON{}, baseGroupsJSON(groups, query)...)})
	}
	io.WriteString(out, baseBlocks(groups, query, details, true))
	if n == 0 {
		fmt.Fprintf(out, "Nothing in force in %s matches \"%s\".\n", name, query)
	}
	if !isIDQuery(query) && !slices.ContainsFunc(groups, func(g app.BaseGroup) bool { return g.Covers }) {
		fmt.Fprintf(out, "The same search without --base asks this project and every linked base at once: %s\n", searchCommand("", query))
	}
	return nil
}

// baseCovered is how many lines the bases that cover the query hold: only
// they answer it, so only they keep it out of the gaps.
func baseCovered(groups []app.BaseGroup) (n int) {
	for _, g := range groups {
		if g.Covers {
			n += len(g.Items) + g.Left
		}
	}
	return n
}

// baseIDs is the ids the groups show, and how many lines the bases hold for
// the query.
func baseIDs(groups []app.BaseGroup) (ids []string, n int) {
	for _, g := range groups {
		for _, r := range g.Items {
			ids = append(ids, r.EntityID)
		}
		n += len(g.Items) + g.Left
	}
	return ids, n
}

// splitGroups parts the groups into those read before the project's answer,
// the bases that cover a question the project does not, and the rest, each
// part in the order of the configuration.
func splitGroups(groups []app.BaseGroup, projectCovers bool) (before, after []app.BaseGroup) {
	for _, g := range groups {
		if g.Covers && !projectCovers {
			before = append(before, g)
		} else {
			after = append(after, g)
		}
	}
	return before, after
}

// printAskedAll closes a search nothing covers by naming who it asked
// (F-0790). quiet is a search that has no such line: --json, --per-doc and
// --history, which ask no base, and one the project covers.
func printAskedAll(out io.Writer, query string, quiet bool, bases []app.Base, groups []app.BaseGroup) {
	if quiet || isIDQuery(query) || slices.ContainsFunc(groups, func(g app.BaseGroup) bool { return g.Covers }) {
		return
	}
	// A base with nothing to show has no group, so the names are the bases'.
	var asked []string
	for _, b := range bases {
		if !slices.ContainsFunc(groups, func(g app.BaseGroup) bool { return g.Base == b.Name && g.Failed }) {
			asked = append(asked, b.Name)
		}
	}
	if len(asked) > 0 {
		fmt.Fprintf(out, "Nothing in force covers this question, and this search already asked this project and its linked bases (%s): "+
			"--base would only list more of the loosely related. To try other words, put them all in one search without --base, "+
			"which asks them all; if nothing covers it either, answer that no rule was found.\n", strings.Join(asked, ", "))
	}
}

// isIDQuery is whether the query looks up an id, of this project or of a base.
func isIDQuery(query string) bool {
	_, _, qualified := domain.SplitQualifiedID(query)
	return qualified || entityID.MatchString(strings.ToUpper(strings.TrimSpace(query)))
}

// baseBlocks is the groups as text, a blank line between two; "" with none.
// alone is a search of one base: only there, or on a group that covers the
// question, is what was left out listed with a command (F-0790).
func baseBlocks(groups []app.BaseGroup, query string, details, alone bool) string {
	var blocks []string
	for _, g := range groups {
		var b strings.Builder
		if g.Notice != "" {
			fmt.Fprintln(&b, g.Notice)
		}
		printSwaps(&b, g.Swaps)
		if len(g.Items) > 0 {
			switch {
			case g.ByID:
				fmt.Fprintf(&b, "In %s:\n", g.Base)
			case g.Covers:
				fmt.Fprintf(&b, "In force in %s:\n", g.Base)
			default:
				fmt.Fprintf(&b, "In %s, loosely related:\n", g.Base)
			}
			for _, r := range g.Items {
				fmt.Fprintln(&b, summaryLine(r))
				if details && r.Snippet != "" {
					fmt.Fprintln(&b, "  "+r.Snippet)
				}
			}
		}
		if g.Left > 0 {
			what := "more in"
			switch {
			case len(g.Items) > 0:
			case g.Covers:
				what = "in force in"
			default:
				what = "loosely related in"
			}
			fmt.Fprintf(&b, "%d %s %s", g.Left, what, g.Base)
			if alone || g.Covers {
				fmt.Fprintf(&b, ": %s", baseCommand(g.Base, query))
			}
			fmt.Fprintln(&b)
		}
		blocks = append(blocks, b.String())
	}
	return strings.Join(blocks, "\n")
}

// baseCommand lists a base's whole group.
func baseCommand(name, query string) string { return searchCommand(" --base "+name, query) }

// searchCommand is the search of query with flags, quoted to run as printed.
func searchCommand(flags, query string) string {
	if strings.HasPrefix(query, "-") {
		flags += " --"
	}
	return "cerne search" + flags + " " + app.QuoteArg(query)
}

// baseGroupJSON is the --json shape of a base's group.
type baseGroupJSON struct {
	Base      string        `json:"base,omitempty"`
	Consulted bool          `json:"consulted"`
	Covers    bool          `json:"covers"`
	Results   []baseHitJSON `json:"results"`
	LeftOut   int           `json:"left_out,omitempty"`
	Command   string        `json:"command,omitempty"` // lists what was left out
	Swaps     []app.Swap    `json:"swaps,omitempty"`
	Notice    string        `json:"notice,omitempty"`
}

type baseHitJSON struct {
	Base string `json:"base"`
	entityHitJSON
}

func baseGroupsJSON(groups []app.BaseGroup, query string) []baseGroupJSON {
	var out []baseGroupJSON
	for _, g := range groups {
		j := baseGroupJSON{Base: g.Base, Consulted: !g.Failed, Covers: g.Covers, Results: []baseHitJSON{}, LeftOut: g.Left, Swaps: g.Swaps, Notice: g.Notice}
		for _, r := range g.Items {
			j.Results = append(j.Results, baseHitJSON{g.Base, entityHitJSON{searchHitJSON{r.EntityID, r.Kind, r.Doc, r.State, r.Title, r.Snippet, r.SupersededBy}, r.Docs}})
		}
		if g.Left > 0 {
			j.Command = baseCommand(g.Base, query)
		}
		out = append(out, j)
	}
	return out
}
