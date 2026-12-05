package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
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
			"ones, 'machine-specific' when the title or body cites a path of this machine, 'may contain a secret' on a credential-like line (shown masked). A similar active note is named, so you can " +
			"choose between 'cerne note errata' and not bringing the item. Listing writes nothing, and the memory folder is never changed. " +
			"--take <file> registers one proposed item as an active note (title and body from the item; --title, --facet, --component, --gist, --when as in 'note new', " +
			"with its duplicate guard, which --force never bypasses); --force takes an item that is not proposed (stays local, machine-specific, may contain a secret), a decision for the human when the item is personal; an item already harvested is never taken again: complement its note with 'cerne note errata'. --leave <file> remembers that the item stays local. " +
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
				if len(splitInforms(facet))+len(splitInforms(component)) == 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "  %s has no tag: add them with 'cerne note retag %s --facet <facet> --component <component>' (the vocabulary: 'cerne tags')\n", n.ID, n.ID)
				}
				if strings.TrimSpace(gist) == "" {
					fmt.Fprintf(cmd.OutOrStdout(), "  %s has no gist: add the one line an agent needs with 'cerne note gist %s \"<line>\"'\n", n.ID, n.ID)
				}
			}
			if acting {
				return nil
			}
			items, err := app.ListHarvest(ctx.repoDir, cache, mem)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			activeNotes := 0
			if all, err := store.LoadAllNotes(ctx.repoDir); err == nil {
				for _, n := range all {
					if n.State == domain.NoteActive {
						activeNotes++
					}
				}
			}
			if asJSON {
				if items == nil {
					items = []app.HarvestItem{}
				}
				return json.NewEncoder(w).Encode(struct {
					Dir         string            `json:"dir"`
					ActiveNotes int               `json:"active_notes"`
					Items       []app.HarvestItem `json:"items"`
				}{mem, activeNotes, items})
			}
			fmt.Fprintf(w, "memory: %s\n", mem)
			fmt.Fprintf(w, "%d active notes; each proposed item lists the closest ones: compare before taking it.\n", activeNotes)
			if len(items) == 0 {
				fmt.Fprintln(w, "No items.")
			}
			for _, it := range items {
				fmt.Fprintf(w, "%s  [%s]  %s  %s\n", it.File, orDash(it.Type), harvestStatus(it), it.Title)
				for _, l := range bodyPreview(it.Body, 3) {
					fmt.Fprintf(w, "    %s\n", l)
				}
				for _, s := range it.Similar {
					fmt.Fprintf(w, "    similar to %s: %s%s\n", s.ID, s.Title, dashGist(s.Gist))
				}
				if len(it.Closest) > 0 {
					fmt.Fprintln(w, "    closest notes - compare before --take:")
					for _, c := range it.Closest {
						fmt.Fprintf(w, "      %s: %s%s\n", c.ID, c.Title, dashGist(c.Gist))
					}
				}
				if len(it.Similar) > 0 {
					fmt.Fprintf(w, "    compare, then choose - same fact: cerne note errata %s; not worth bringing: --leave <file>; a different fact: --take <file> --force (plus --title when its title hits the note new guard)\n", it.Similar[0].ID)
				}
			}
			if len(items) > 0 {
				fmt.Fprintf(w, "Take one item: cerne note harvest --take <file> --facet <facet> --component <component> --gist \"<line>\" (cerne tags lists the vocabulary)\n")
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
	cmd.Flags().BoolVar(&force, "force", false, "with --take: take an item that is not proposed (never bypasses the duplicate guard)")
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
	case "similar":
		return "similar to an active note (not proposed)"
	case "secret":
		return "may contain a secret: " + strings.TrimSpace(it.SecretLine)
	}
	return "stays local (" + it.Reason + ")"
}

// bodyPreview is the first n non-empty lines of body, cut at 120 runes, with
// an ellipsis line when more follow: what an item carries, before it is taken.
func bodyPreview(body string, n int) []string {
	var out []string
	for _, l := range strings.Split(body, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(out) == n {
			return append(out, "...")
		}
		if r := []rune(l); len(r) > 120 {
			l = string(r[:120]) + "..."
		}
		out = append(out, l)
	}
	return out
}

func dashGist(g string) string {
	if g == "" {
		return ""
	}
	return " - " + g
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
