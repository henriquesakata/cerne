package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

func newNoteHarvestCmd(dir *string) *cobra.Command {
	var from, take, leave, title, facet, component, gist string
	var when []string
	var force, asJSON bool
	cmd := &cobra.Command{
		Use:   "harvest",
		Short: "Bring the project knowledge of the agent's local memory into notes, one item at a time",
		Long: "Lists the items of the agent's local Claude Code memory folder of this project (the main checkout's, also from a worktree; " +
			"--from <folder> points at another) with a proposal: 'propose' for project and reference items, 'stays local' for user and feedback " +
			"ones, 'machine-specific' when the body cites a path of this machine (the line is shown). A similar active note is named, so you can " +
			"choose between 'cerne note errata' and not bringing the item. Listing writes nothing, and the memory folder is never changed. " +
			"--take <file> registers one proposed item as an active note (title and body from the item; --title, --facet, --component, --gist, --when as in 'note new', " +
			"with its duplicate guard); --force takes an item that is not proposed and bypasses that guard. --leave <file> remembers that the item stays local. " +
			"What was harvested or left is remembered in the project cache: an item that changed after its harvest comes back. Never bulk-sync: decide item by item.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			acting := take != "" || leave != ""
			for _, f := range []string{"title", "facet", "component", "gist", "when", "force"} {
				if cmd.Flags().Changed(f) && take == "" {
					return fmt.Errorf("--%s only goes with --take", f)
				}
			}
			ctx, err := resolveProject(*dir)
			if err != nil {
				return err
			}
			mem, err := app.HarvestMemoryDir(ctx.projDir, from)
			if err != nil {
				return err
			}
			cache := filepath.Dir(ctx.repoDir)
			switch {
			case leave != "":
				if err := app.LeaveHarvest(ctx.repoDir, cache, mem, leave); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s stays local (remembered).\n", leave)
			case take != "":
				n, err := app.TakeHarvest(ctx.repoDir, ctx.projDir, cache, mem, take, app.HarvestTake{
					Title: title, Facets: splitInforms(facet), Components: splitInforms(component), When: when, Gist: gist, Force: force})
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "✓ %s created (active) from %s. Run 'cerne pull' to materialize locally.\n", n.ID, take)
			}
			if acting {
				return nil
			}
			items, err := app.ListHarvest(ctx.repoDir, cache, mem)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if items == nil {
					items = []app.HarvestItem{}
				}
				return json.NewEncoder(w).Encode(items)
			}
			if len(items) == 0 {
				fmt.Fprintf(w, "No items in %s.\n", mem)
			}
			for _, it := range items {
				fmt.Fprintf(w, "%s  [%s]  %s  %s\n", it.File, orDash(it.Type), harvestStatus(it), it.Title)
				for _, s := range it.Similar {
					fmt.Fprintf(w, "    similar to %s: %s (complement it with 'cerne note errata', or do not bring it)\n", s.ID, s.Title)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "memory folder to read (default: the project's Claude Code memory folder)")
	cmd.Flags().StringVar(&take, "take", "", "register this listed item as an active note")
	cmd.Flags().StringVar(&leave, "leave", "", "remember that this listed item stays local")
	cmd.Flags().StringVar(&title, "title", "", "with --take: the note title (default: the item's)")
	cmd.Flags().StringVar(&facet, "facet", "", "with --take: facets (comma-separated)")
	cmd.Flags().StringVar(&component, "component", "", "with --take: components (comma-separated)")
	cmd.Flags().StringVar(&gist, "gist", "", "with --take: the note's one-line gist")
	cmd.Flags().StringArrayVar(&when, "when", nil, "with --take: trigger (repeatable): edit:<path> or bash:<words>")
	cmd.Flags().BoolVar(&force, "force", false, "with --take: take an item that is not proposed, and bypass the duplicate guard")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	cmd.MarkFlagsMutuallyExclusive("take", "leave")
	return cmd
}

func harvestStatus(it app.HarvestItem) string {
	switch it.State {
	case "harvested":
		return "harvested (" + it.Note + ")"
	case "left":
		return "left local"
	case "changed":
		return "changed after harvest (" + it.Note + ")"
	}
	switch it.Verdict {
	case "propose":
		return "propose"
	case "machine":
		return "machine-specific: " + strings.TrimSpace(it.MachineLine)
	}
	return "stays local (" + it.Reason + ")"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
