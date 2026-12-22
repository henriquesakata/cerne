package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/hooks"
)

func newHarnessCmd() *cobra.Command {
	var dir string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "harness",
		Short: "Report the project's effective agent harness (read-only inventory)",
		Long:  "Lists every piece of the effective agent harness — cerne-managed hooks and skills (with drift against this build), MCP servers, marketplace plugins, context files, provider parity, and the coverage of each agent with its state and setup steps — with the origin layer and the repair command when one applies. Same payload as GET /api/harness (F-0251).",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runHarness(cmd, dir, asJSON)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit the inventory as JSON")
	return cmd
}

func runHarness(cmd *cobra.Command, dir string, asJSON bool) error {
	ctx, err := resolvePaths(dir)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	inv := harness.Inspect(harness.Options{ProjDir: ctx.projDir, RepoDir: ctx.repoDir, Home: home, CopilotHome: harness.CopilotHomeDir(home)})

	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(inv)
	}

	fmt.Fprintf(out, "cerne %s — harness inventory\n", inv.Version)
	for _, c := range inv.Classes {
		if len(c.Items) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n%s\n", c.Name)
		w := tabwriter.NewWriter(out, 2, 4, 2, ' ', 0)
		for _, it := range c.Items {
			detail := it.Detail
			if it.Fix != "" {
				if detail != "" {
					detail += " — "
				}
				detail += "fix: " + it.Fix
			}
			outside := ""
			if it.OutsideRepo {
				outside = " (outside repo)"
			}
			fmt.Fprintf(w, "  %s\t%s\t%s%s\t%s\n", it.Name, it.State, it.Origin, outside, detail)
		}
		w.Flush()
	}
	var degraded []harness.Layer
	for _, l := range inv.Layers {
		if !l.Readable && l.Error != "not present" {
			degraded = append(degraded, l)
		}
	}
	if len(degraded) > 0 {
		fmt.Fprintln(out, "\nlayers with problems")
		for _, l := range degraded {
			fmt.Fprintf(out, "  %s: %s\n", l.Path, l.Error)
		}
	}
	printCoverage(out, inv.Coverage)
	return nil
}

// printCoverage is the coverage of the --json payload as text (F-0662): one
// line per agent with its state and the three counts, never summed; then the
// assets of the detected agents and of Codex, and the steps of each one.
func printCoverage(out io.Writer, coverage []harness.ProviderCoverage) {
	fmt.Fprintln(out, "\ncoverage by provider")
	w := tabwriter.NewWriter(out, 2, 4, 2, ' ', 0)
	for _, c := range coverage {
		state, looked := "configured", ""
		switch c.State {
		case harness.CoverageNotDetected:
			state = "not detected in project"
			looked = "\tlooked for " + strings.Join(c.DetectedBy, ", ")
		case harness.CoverageIncomplete:
			state = "detected but incomplete"
		}
		fmt.Fprintf(w, "  %s\t%s\t%d installable, %d unsupported, %d from other surfaces%s\n",
			c.Provider, state, c.Counts.Installable, c.Counts.Unsupported, c.Counts.OtherSurfaces, looked)
	}
	w.Flush()
	for _, c := range coverage {
		if c.Detected || c.Provider == string(hooks.ProviderCodex) {
			if len(c.Assets) > 0 {
				fmt.Fprintf(out, "\n%s assets\n", c.Provider)
				for _, it := range c.Assets {
					fmt.Fprintf(w, "  %s\t%s\t%s\t%s", it.Name, it.State, it.Origin, it.Path)
					if it.Detail != "" {
						fmt.Fprintf(w, "\t%s", it.Detail)
					}
					fmt.Fprintln(w)
				}
				w.Flush()
			}
		}
		if len(c.Steps) == 0 {
			continue
		}
		heading := "steps"
		if c.State == harness.CoverageConfigured {
			heading = "not verified by cerne"
		}
		fmt.Fprintf(out, "\n%s %s\n", c.Provider, heading)
		for i, s := range c.Steps {
			fmt.Fprintf(out, "  %d. %s\n", i+1, s.Text)
			if cmd := strings.TrimSpace(s.Command); cmd != "" {
				fmt.Fprintf(out, "       %s\n", strings.ReplaceAll(cmd, "\n", "\n       "))
			}
		}
	}
}
