package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// briefItem is one entity in the cheap map: id, state and title only — no path,
// no body. The materialized path is reconstructible from the id, so brief omits
// it to stay token-lean (its whole reason to exist beside the path-heavy
// CONTEXT.md): an agent loads the entire map cheaply, then 'cerne show <id>'
// only the few entities it needs.
type briefItem struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Title string `json:"title"`
}

// briefData is the whole project map grouped by kind.
type briefData struct {
	Features   []briefItem `json:"features"`
	Decisions  []briefItem `json:"decisions"`
	Runbooks   []briefItem `json:"runbooks"`
	Notes      []briefItem `json:"notes"`
	References []briefItem `json:"references"`
	Research   []briefItem `json:"research"` // F-0548: no lifecycle, so its state reads "recorded"
	Caveats    []briefItem `json:"caveats"`  // F-0699: resolved and dropped are history
	Counts     briefCounts `json:"counts"`
	history    int         // entities left out as history, to say they exist
	empty      string      // what an empty base says
}

// briefCounts is what the live map counts instead of listing (F-0744); the
// numbers are the same with --all, where the lists come whole.
type briefCounts struct {
	Done       int `json:"done"`
	References int `json:"references"` // current ones
	Research   int `json:"research"`
}

func newBriefCmd() *cobra.Command {
	var dir string
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "brief",
		Short: "Cheap map of what is live: id + state + title (priming)",
		Long: "Prints a cheap map of what is live — id, state and title of the features not yet done " +
			"and of the decisions, runbooks, notes and caveats in force, grouped by kind, WITHOUT paths or prose. " +
			"Done features, references and research are counted, each with the command that lists them. Meant for " +
			"loading the whole map at once and then 'cerne show <id>' only on the ones that matter. --all lists " +
			"everything, history included. --json for structured output, with the numbers in \"counts\".",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBrief(cmd, dir, all, asJSON)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().BoolVar(&all, "all", false, "list everything: done, references, research and history")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func runBrief(cmd *cobra.Command, dir string, all, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	data, err := collectBrief(ctx.repoDir, all)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(data)
	}
	data.empty = "Empty project. " + firstEntityHint(ctx.projDir, "Create the first entity with 'cerne feature new'.")
	renderBrief(out, data, all)
	return nil
}

// firstEntityHint is what an empty base is told to do: featureHint, or, in a
// project that refuses feature new (F-0809), to record knowledge.
func firstEntityHint(projDir, featureHint string) string {
	if project.FeaturesEnabled(projDir) {
		return featureHint
	}
	return "The feature flow is off here: record what you know with 'cerne note new', or a source with 'cerne reference new'."
}

// collectBrief reads every entity from the backend store (not the .docs/
// projection, so it sees current state even when .docs/ is stale) and maps each
// to an id/state/title triple. Unless all is set, terminal entities
// (superseded/rejected/obsolete) are omitted, and done cards, references and
// research are counted instead of listed (F-0744).
func collectBrief(repoDir string, all bool) (briefData, error) {
	var d briefData
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return d, err
	}
	omit := func(state string) bool {
		if all || !domain.Abandoned(state) {
			return false
		}
		d.history++
		return true
	}
	for _, f := range features {
		if f.State == domain.StateDone {
			d.Counts.Done++
			if !all {
				continue
			}
		}
		if omit(string(f.State)) {
			continue
		}
		d.Features = append(d.Features, briefItem{ID: f.ID, State: string(f.State), Title: f.Title})
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return d, err
	}
	for _, x := range decisions {
		if omit(string(x.State)) {
			continue
		}
		d.Decisions = append(d.Decisions, briefItem{ID: x.ID, State: string(x.State), Title: x.Title})
	}
	runbooks, err := store.LoadAllRunbooks(repoDir)
	if err != nil {
		return d, err
	}
	for _, x := range runbooks {
		if omit(string(x.State)) {
			continue
		}
		d.Runbooks = append(d.Runbooks, briefItem{ID: x.ID, State: string(x.State), Title: x.Title})
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return d, err
	}
	for _, x := range notes {
		if omit(string(x.State)) {
			continue
		}
		d.Notes = append(d.Notes, briefItem{ID: x.ID, State: string(x.State), Title: x.Title})
	}
	references, err := store.LoadAllReferences(repoDir)
	if err != nil {
		return d, err
	}
	for _, x := range references {
		if omit(string(x.State)) {
			continue
		}
		if !domain.Abandoned(string(x.State)) {
			d.Counts.References++
		}
		if all {
			d.References = append(d.References, briefItem{ID: x.ID, State: string(x.State), Title: x.Title})
		}
	}
	research, err := store.LoadAllResearch(repoDir)
	if err != nil {
		return d, err
	}
	for _, x := range research {
		d.Counts.Research++
		if all {
			d.Research = append(d.Research, briefItem{ID: x.ID, State: "recorded", Title: x.Title})
		}
	}
	caveats, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return d, err
	}
	for _, x := range caveats {
		if !all && x.State != domain.CaveatActive {
			d.history++
			continue
		}
		d.Caveats = append(d.Caveats, briefItem{ID: x.ID, State: string(x.State), Title: x.Title})
	}
	return d, nil
}

// renderBrief writes the cheap map: per non-empty kind, a "HEADER (n)" line then
// one "  <id>  <state>  <title>" row per entity, the state column padded for
// alignment. No paths, no bodies — that is the point. Without all, what was
// counted instead of listed gets one line with the command that lists it, so
// no reader takes the map for the whole project (F-0744).
func renderBrief(out io.Writer, d briefData, all bool) {
	var counted briefCounts
	history := 0
	if !all {
		counted, history = d.Counts, d.history
	}
	groups := []struct {
		header  string
		items   []briefItem
		counted int    // left out of the list
		list    string // the command that lists them
	}{
		{"FEATURES", d.Features, counted.Done, "cerne feature list --state done"},
		{"DECISIONS", d.Decisions, 0, ""},
		{"RUNBOOKS", d.Runbooks, 0, ""},
		{"NOTES", d.Notes, 0, ""},
		{"REFERENCES", d.References, counted.References, "cerne reference list"},
		{"RESEARCH", d.Research, counted.Research, "cerne research list"},
		{"CAVEATS", d.Caveats, 0, ""},
	}
	total, left := 0, 0
	for _, g := range groups {
		if len(g.items) == 0 && g.counted == 0 {
			continue
		}
		width := 0
		for _, it := range g.items {
			if n := len(it.State); n > width {
				width = n
			}
		}
		if len(g.items) == 0 && g.header != "FEATURES" {
			fmt.Fprintf(out, "%s (%d), not listed: %s\n", g.header, g.counted, g.list)
		} else {
			fmt.Fprintf(out, "%s (%d)\n", g.header, len(g.items))
		}
		for _, it := range g.items {
			fmt.Fprintf(out, "  %s  %-*s  %s\n", it.ID, width, it.State, it.Title)
		}
		if g.header == "FEATURES" && g.counted > 0 {
			if len(g.items) == 0 {
				fmt.Fprintf(out, "  No open card: all %d are done. List them: %s\n", g.counted, g.list)
			} else {
				fmt.Fprintf(out, "  %d done, not listed: %s\n", g.counted, g.list)
			}
		}
		fmt.Fprintln(out)
		total += len(g.items)
		left += g.counted
	}
	const everything = "Everything, history included: cerne brief --all"
	switch {
	case total+left > 0 && left+history > 0:
		// Not the project's size: say what the number counts.
		fmt.Fprintf(out, "Total listed above: %d entity(ies)\n", total)
		fmt.Fprintln(out, everything)
	case total+left > 0:
		fmt.Fprintf(out, "Total: %d entity(ies)\n", total)
	case history > 0:
		fmt.Fprintln(out, "Only history here. "+everything)
	default:
		fmt.Fprintln(out, d.empty)
	}
}
