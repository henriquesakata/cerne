package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/store"
)

// statusStateShort is the compact label for a feature state, used in the
// EPICS child list.
var statusStateShort = map[domain.FeatureState]string{
	domain.StateCandidate:     "candidate",
	domain.StateApproved:      "approved",
	domain.StateInDevelopment: "in development",
	domain.StateImplemented:   "implemented",
	domain.StateDone:          "done",
	domain.StateSuperseded:    "superseded",
	domain.StateRejected:      "rejected",
}

// statusGroup pairs a feature state with its table header, in the
// fixed display order of `cerne status`.
type statusGroup struct {
	state  domain.FeatureState
	header string
}

var statusDefaultGroups = []statusGroup{
	{domain.StateInDevelopment, "IN DEVELOPMENT"},
	{domain.StateApproved, "APPROVED"},
	{domain.StateCandidate, "CANDIDATES"},
	{domain.StateImplemented, "IMPLEMENTED"},
}

// statusTerminalGroups are listed only with --all; done cards are counted by
// default (F-0744).
var statusTerminalGroups = []statusGroup{
	{domain.StateDone, "DONE"},
	{domain.StateSuperseded, "SUPERSEDED"},
	{domain.StateRejected, "REJECTED"},
}

// activeGroups is the lean view (cerne status --active): only the non-terminal
// work an agent is likely picking up. Implemented history is omitted — it is the
// bulk of a mature board and pure noise for "what should I work on".
var activeGroups = []statusGroup{
	{domain.StateInDevelopment, "IN DEVELOPMENT"},
	{domain.StateApproved, "APPROVED"},
	{domain.StateCandidate, "CANDIDATES"},
}

func newStatusCmd() *cobra.Command {
	var dir string
	var all, active, asJSON, open, person bool
	cmd := &cobra.Command{
		Use:   "status [--person [<id>]]",
		Short: "Show open features and epics by state",
		Long: "Shows the features not yet done, grouped by state, and the open epics with their open children. " +
			"Done features and finished epics are counted, each with the command that lists them. --active also " +
			"hides the implemented ones waiting for acceptance; --all lists every feature and epic, history " +
			"included. --json always carries every feature. --person is the board for a person reading a chat, by whose " +
			"turn it is; --person <id> is one card, with the link to its document.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if person {
				ctx, err := resolveProject(dir)
				if err != nil {
					return err
				}
				id := ""
				if len(args) == 1 {
					id = args[0]
				}
				return runPersonStatus(cmd.OutOrStdout(), ctx, id)
			}
			if len(args) > 0 {
				return fmt.Errorf("status takes a card id only with --person: run 'cerne status --person %s'", plain(args[0]))
			}
			return runStatus(cmd, dir, all, active, asJSON, open)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().BoolVar(&all, "all", false, "list every feature and epic: done, superseded and rejected too")
	cmd.Flags().BoolVar(&active, "active", false, "show only active work (hides IMPLEMENTED, done and terminals; wins over --all)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output (all features)")
	// --open narrows --json to the live map the MCP status tool returns
	// (F-0744); the plain --json keeps every card, because scripts read it.
	cmd.Flags().BoolVar(&open, "open", false, "with --json: open cards and epics, the rest counted")
	_ = cmd.Flags().MarkHidden("open")
	cmd.Flags().BoolVar(&person, "person", false, "the open cards by whose turn it is, short, or one card with the link to its document")
	for _, other := range []string{"all", "active", "json", "open"} {
		cmd.MarkFlagsMutuallyExclusive("person", other)
	}
	return cmd
}

func runStatus(cmd *cobra.Command, dir string, all, active, asJSON, open bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	features, err := store.LoadAllFeatures(ctx.repoDir)
	if err != nil {
		return err
	}
	historicals, err := store.LoadAllHistoricals(ctx.repoDir)
	if err != nil {
		return err
	}
	caveats, err := activeCaveats(ctx.repoDir)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()

	gauntlet := "on"
	if !ctx.cfg.Gates.GauntletEnabled() {
		gauntlet = "off"
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if open {
			return enc.Encode(openStatus(features, len(historicals), active, gauntlet, ctx.cfg.Gates.ApproveGate(), caveats))
		}
		return enc.Encode(struct {
			Features    []onHoldMark       `json:"features"`
			Historicals []store.Historical `json:"historicals"`
			Gauntlet    string             `json:"gauntlet"`          // "on" | "off" (light mode, F-0364)
			Caveats     []store.Caveat     `json:"caveats,omitempty"` // the active ones (F-0699)
		}{markHolds(ctx.cfg.Gates.ApproveGate(), features), historicals, gauntlet, caveats})
	}
	// Light mode is a choice the reader must see (F-0364): one line, only
	// when the Gauntlet is off, so a project with it on reads as before —
	// and last, so a parser of the first line reads what it read before.
	if gauntlet == "off" {
		defer fmt.Fprintln(out, `Gauntlet: off (light mode) — turn it on in the Settings screen of cerne ui, or run: cerne settings set gates.gauntlet on --scope project`)
	}
	if active {
		if len(caveats) > 0 { // F-0699: every agent's warning, before the work
			now := time.Now()
			fmt.Fprintf(out, "CAVEATS (%d)\n", len(caveats))
			for _, c := range caveats {
				fmt.Fprintln(out, "  "+materialize.CaveatLine(c, now))
			}
			fmt.Fprintln(out)
		}
	}

	// F-0744: without --all the done cards are one line, not a list.
	full := all && !active
	done, implemented, pending, history := 0, 0, 0, len(historicals)
	for _, f := range features {
		switch f.State {
		case domain.StateDone:
			done++
		case domain.StateSuperseded, domain.StateRejected:
			history++
		case domain.StateImplemented:
			implemented++
			pending++
		default:
			pending++
		}
	}

	if !full && done+pending == 0 && history > 0 {
		fmt.Fprintln(out, "Only history here. Everything, history included: cerne status --all")
		return nil
	}

	if len(features) == 0 && !(all && len(historicals) > 0) {
		fmt.Fprintln(out, "No features yet. "+firstEntityHint(ctx.projDir, "Create the first one with 'cerne feature new'."))
		return nil
	}

	// --active is the most restrictive view and wins over --all.
	groups := statusDefaultGroups
	switch {
	case active:
		groups = activeGroups
	case all:
		groups = append(append([]statusGroup{}, statusDefaultGroups...), statusTerminalGroups...)
	}

	shown, total, width, held := statusRows(groups, features, ctx.cfg.Gates.ApproveGate())
	for _, g := range shown {
		fmt.Fprintf(out, "%s (%d)\n", g.header, len(g.features))
		for _, f := range g.features {
			fmt.Fprintln(out, statusLine(f, width))
		}
		fmt.Fprintln(out)
	}
	printOnHold(out, held, nil)
	const listDone = "cerne feature list --state done"
	allDone := !full && done > 0 && pending == 0
	var hidden []string // what --active leaves out
	if implemented > 0 {
		hidden = append(hidden, fmt.Sprintf("%d implemented (cerne status)", implemented))
	}
	if done > 0 && !allDone {
		hidden = append(hidden, fmt.Sprintf("%d done (%s)", done, listDone))
	}
	switch {
	case allDone:
		fmt.Fprintf(out, "No open card: all %d are done. List them: %s\n\n", done, listDone)
	case active && len(hidden) > 0:
		fmt.Fprintf(out, "Not listed with --active: %s\n\n", strings.Join(hidden, ", "))
	case !full && !active && done > 0:
		fmt.Fprintf(out, "DONE (%d), not listed: %s\n\n", done, listDone)
	}
	if !full && !active {
		total += done
	}
	fmt.Fprintf(out, "Total: %d feature(s)\n", total)

	renderEpics(out, features, full)

	// Historical entities are terminal by definition; they only show under
	// --all, in their own section after the feature totals.
	if all && !active && len(historicals) > 0 {
		fmt.Fprintf(out, "\nHISTORICALS (%d)\n", len(historicals))
		for _, h := range historicals {
			line := "  " + h.ID + "  " + h.Name
			if h.SupersededBy != "" {
				line += " → " + h.SupersededBy
			}
			fmt.Fprintln(out, line)
		}
	}
	return nil
}

type statusSection struct {
	header   string
	features []store.Feature
}

// statusRows is the sections the table prints, the cards in them, the width of
// the module column, and how many cards on hold it left out (F-0810).
func statusRows(groups []statusGroup, features []store.Feature, gate string) (shown []statusSection, total, width, held int) {
	for _, g := range groups {
		var fs []store.Feature
		for _, f := range features {
			switch {
			case f.State != g.state:
			case app.QueueHold(gate, f) != "":
				held++
			default:
				fs = append(fs, f)
				width = max(width, utf8.RuneCountInString(f.Module))
			}
		}
		if len(fs) > 0 {
			total += len(fs)
			shown = append(shown, statusSection{g.header, fs})
		}
	}
	return shown, total, width, held
}

type openEpic struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
}

type openCounts struct {
	Done        int `json:"done"`
	Implemented int `json:"implemented,omitempty"` // counted only with --active
	Superseded  int `json:"superseded"`
	Rejected    int `json:"rejected"`
	EpicsDone   int `json:"epics_done"`
	Historicals int `json:"historicals"`
}

type openAnswer struct {
	Features []onHoldMark   `json:"features"`
	Epics    []openEpic     `json:"epics"`
	Counts   openCounts     `json:"counts"`
	Gauntlet string         `json:"gauntlet"`
	Caveats  []store.Caveat `json:"caveats,omitempty"`
}

// openStatus is `status --json --open` (F-0744): what is live as data, what is
// finished as numbers.
func openStatus(features []store.Feature, historicals int, active bool, gauntlet, gate string, caveats []store.Caveat) openAnswer {
	a := openAnswer{Features: []onHoldMark{}, Epics: []openEpic{}, Gauntlet: gauntlet, Caveats: caveats}
	a.Counts.Historicals = historicals
	for _, f := range features {
		switch {
		case f.State == domain.StateDone:
			a.Counts.Done++
		case f.State == domain.StateSuperseded:
			a.Counts.Superseded++
		case f.State == domain.StateRejected:
			a.Counts.Rejected++
		case f.State == domain.StateImplemented && active:
			a.Counts.Implemented++
		default:
			a.Features = append(a.Features, onHoldMark{f, app.QueueHold(gate, f)})
		}
	}
	rows, finished := epicRows(features)
	a.Counts.EpicsDone = finished
	for _, r := range rows {
		if r.open {
			done, total := store.EpicProgress(r.children)
			a.Epics = append(a.Epics, openEpic{r.epic.ID, r.epic.Title, done, total})
		}
	}
	return a
}

// statusLine renders one table row: ID, module padded to width, title,
// plus "→ <id>" on superseded features. Columns separated by two spaces;
// the module column is omitted entirely when no shown feature has one.
func statusLine(f store.Feature, width int) string {
	var b strings.Builder
	b.WriteString("  " + f.ID + "  ")
	if width > 0 {
		b.WriteString(f.Module)
		b.WriteString(strings.Repeat(" ", width-utf8.RuneCountInString(f.Module)+2))
	}
	b.WriteString(f.Title)
	if f.State == domain.StateSuperseded && f.SupersededBy != "" {
		b.WriteString(" → " + f.SupersededBy)
	}
	return b.String()
}

// renderEpics prints the EPICS section: the open epics with their
// implemented/total progress and, underneath, the live children not yet done;
// finished epics are counted (F-0744). With full, every epic and child is
// listed. A child pointing at a missing parent is left to the lint, not shown
// here. No output when there are no epics.
func renderEpics(out io.Writer, features []store.Feature, full bool) {
	rows, finished := epicRows(features)
	if full {
		finished = 0
	} else {
		rows = slices.DeleteFunc(rows, func(r epicRow) bool { return !r.open })
	}

	if len(rows) == 0 && finished == 0 {
		return
	}

	fmt.Fprintf(out, "\nEPICS (%d)\n", len(rows))
	for _, r := range rows {
		done, total := store.EpicProgress(r.children)
		fmt.Fprintf(out, "  %s  %s — %d/%d implemented\n", r.epic.ID, r.epic.Title, done, total)
		for _, c := range r.children {
			if !full && c.State == domain.StateDone {
				continue // counted in n/m
			}
			fmt.Fprintf(out, "    %s  [%s]  %s\n", c.ID, statusStateShort[c.State], c.Title)
		}
	}
	if finished > 0 {
		fmt.Fprintf(out, "  %d finished epic(s), not listed: cerne status --all\n", finished)
	}
}

// epicRow is a card with at least one live child (not superseded/rejected).
// It is open while the card is not finished or a live child is not done.
type epicRow struct {
	epic     store.Feature
	children []store.Feature
	open     bool
}

// epicRows returns the epics sorted by id and how many of them are finished.
func epicRows(features []store.Feature) (rows []epicRow, finished int) {
	byID := make(map[string]store.Feature, len(features))
	for _, f := range features {
		byID[f.ID] = f
	}
	childrenByParent := store.ChildrenByParent(features)
	for _, id := range slices.Sorted(maps.Keys(childrenByParent)) {
		epic, ok := byID[id]
		if !ok {
			continue // dangling parent: a lint concern
		}
		r := epicRow{epic: epic, open: epic.State != domain.StateDone &&
			epic.State != domain.StateSuperseded && epic.State != domain.StateRejected}
		for _, c := range childrenByParent[id] {
			if c.State == domain.StateSuperseded || c.State == domain.StateRejected {
				continue
			}
			r.children = append(r.children, c)
			r.open = r.open || c.State != domain.StateDone
		}
		if len(r.children) == 0 {
			continue
		}
		if !r.open {
			finished++
		}
		rows = append(rows, r)
	}
	return rows, finished
}

// activeCaveats are the caveats still in force (F-0699), in id order.
func activeCaveats(repoDir string) ([]store.Caveat, error) {
	all, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return nil, err
	}
	var out []store.Caveat
	for _, c := range all {
		if c.State == domain.CaveatActive {
			out = append(out, c)
		}
	}
	return out, nil
}
