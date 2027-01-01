package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

func runKnowledgeStats(cmd *cobra.Command, dir, since string, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	sinceTime, err := parseSince(since)
	if err != nil {
		return err
	}
	rep, err := app.KnowledgeStats(ctx.repoDir, sinceTime, time.Now().UTC())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	renderKnowledgeStats(out, rep)
	return nil
}

func renderKnowledgeStats(out io.Writer, r app.KnowledgeReport) {
	fmt.Fprint(out, "Knowledge used by delivered cards — from the record each completion wrote\n\n")
	fmt.Fprintf(out, "%d delivered cards with a record, %d without (epics out).\n", r.With, r.Without)
	if note := noWeightsNote(r.Unpriced); note != "" {
		fmt.Fprintln(out, "Weighted tokens: "+note+".")
	}
	defer printNoisyRules(out, r.NoisyRules)
	if r.With == 0 {
		return
	}
	printUsageTotals(out, "", r.With, r.Totals)
	printUsageGroups(out, "By cerne version", r.ByVersion)
	printUsageGroups(out, "By notes.suggest_max", r.BySuggestMax)
	printScoreBands(out, r.ScoreBands, r.With)
	fmt.Fprintln(out, "\nThese are counts: they do not show that a note changed an outcome.")
	fmt.Fprintln(out, "Each card beside its outcome: cerne stats --knowledge --json")
}

func printScoreBands(out io.Writer, s *app.ScoreBands, cards int) {
	if s == nil {
		fmt.Fprintln(out, "\nBy score: not measured (no record has table rows).")
		return
	}
	fmt.Fprintf(out, "\nBy score (notes the score decided, table rows 8 and 9; measured on %d of %d cards):\n", s.Cards, cards)
	for i, b := range s.Bands {
		held := ""
		if i == 0 { // only the first band holds
			held = fmt.Sprintf("; %d held ones opened by their card", b.HeldOpened)
		}
		fmt.Fprintf(out, "  %s: %d notes, %d helped, %d noise%s\n", b.Band, b.Notes, b.Helped, b.Noise, held)
	}
}

func printNoisyRules(out io.Writer, rules []app.NoisyRule) {
	if len(rules) == 0 {
		return
	}
	fmt.Fprintln(out, "\nRules two or more cards called noise at their moment and that never helped (all time):")
	for _, n := range rules {
		today := "no condition"
		if len(n.When) > 0 {
			today = strings.Join(n.When, ", ")
		}
		fmt.Fprintf(out, "  %s  %s — noise on %s; today: %s\n    change: %s\n", n.ID, n.Title, strings.Join(n.Noise, ", "), today, n.Change)
	}
}

func printUsageGroups(out io.Writer, title string, groups []app.UsageGroup) {
	fmt.Fprintf(out, "\n%s:\n", title)
	for _, g := range groups {
		note := ""
		if g.TooFew {
			note = fmt.Sprintf(" — too few cards to compare (%d of %d)", g.Cards, app.MinCardGroup)
		}
		fmt.Fprintf(out, "  %s (%d cards)%s\n", g.Value, g.Cards, note)
		printUsageTotals(out, "    ", g.Cards, g.UsageTotals)
	}
}

func printUsageTotals(out io.Writer, indent string, cards int, t app.UsageTotals) {
	cut := "cut by the limit: not measured"
	if t.NotesCut != nil {
		cut = fmt.Sprintf("%d cut by the limit", *t.NotesCut)
		if t.CutCards < cards {
			cut += fmt.Sprintf(" (measured on %d of %d cards)", t.CutCards, cards)
		}
	}
	fmt.Fprintf(out, "%s%d notes shown, %d opened; %s\n", indent, t.NotesShown, t.NotesOpened, cut)
	if t.NotesCritic > 0 {
		fmt.Fprintf(out, "%s%d notes sent to a critic with the diff, not counted as shown\n", indent, t.NotesCritic)
	}
	fmt.Fprintf(out, "%scut notes opened anyway: %s\n", indent, byPosition(t.CutOpened))
	fmt.Fprintf(out, "%sreads by search position: %s\n", indent, byPosition(t.Reads))
}

// byPosition is "position 1: 3, position 4: 1", or "none".
func byPosition(m map[int]int) string {
	var parts []string
	for _, pos := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, fmt.Sprintf("position %d: %d", pos, m[pos]))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
