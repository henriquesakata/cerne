package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/spectmpl"
)

// compareAnswer is `cost compare --json`: the screen's block for one role.
type compareAnswer struct {
	Role      string `json:"role"`
	Since     string `json:"since"`
	Until     string `json:"until"`
	MinSample int    `json:"min_sample"`
	app.RoleComparison
}

func newCostCompareCmd() *cobra.Command {
	var dir, role, level, since, until string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "compare",
		Short: "What each model and effort cost in one role, next to the rework of the cards (F-0829)",
		Long: "The Costs screen's block 'Model and effort per role', with the same numbers: the delivered cards of the period with a stamped cost, " +
			"grouped by the model and effort that did 80% or more of the role's weighted cost, within one level. " +
			"Without --level, the level with the most measured cards. Agent time, rework, critic finding and judge defeat are of the whole card, not of the role.",
		Example: "  cerne cost compare --role builder",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCostCompare(cmd, dir, role, app.CostsQuery{Level: level}, since, until, asJSON)
		},
	}
	cmd.Flags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.Flags().MarkHidden("dir")
	cmd.Flags().StringVar(&role, "role", "builder", "builder, critic, judge or main")
	cmd.Flags().StringVar(&level, "level", "", "card level as the specs write it, or unknown")
	cmd.Flags().StringVar(&since, "since", "", "first day of the period, YYYY-MM-DD (default: the last 8 weeks)")
	cmd.Flags().StringVar(&until, "until", "", "last day of the period, YYYY-MM-DD (default: today)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "machine-readable JSON output")
	return cmd
}

func runCostCompare(cmd *cobra.Command, dir, role string, q app.CostsQuery, since, until string, asJSON bool) error {
	if !slices.Contains(app.ComparedRoles, role) {
		last := len(app.ComparedRoles) - 1
		return fmt.Errorf("unknown role %q: want %s or %s", role, strings.Join(app.ComparedRoles[:last], ", "), app.ComparedRoles[last])
	}
	level, err := compareLevel(q.Level)
	if err != nil {
		return err
	}
	q.Level = level
	now := time.Now().UTC()
	q.Since, q.Until = app.DefaultCostsPeriod(now)
	for flag, p := range map[string]struct {
		text string
		day  *time.Time
	}{"--since": {since, &q.Since}, "--until": {until, &q.Until}} {
		if p.text == "" {
			continue
		}
		d, err := time.Parse(time.DateOnly, p.text)
		if err != nil {
			return fmt.Errorf("%s takes a date as YYYY-MM-DD, got %q", flag, p.text)
		}
		*p.day = d
	}
	if q.Since.After(q.Until) {
		return errors.New("since is after until")
	}
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	rep, err := app.Costs(ctx.repoDir, q, now)
	if err != nil {
		return err
	}
	c, out := rep.RoleModels[role], cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(compareAnswer{role, rep.Since, rep.Until, rep.MinSample, c})
	}
	fmt.Fprintf(out, "Period: %s to %s\n", rep.Since, rep.Until)
	renderComparison(out, role, rep.MinSample, c)
	return nil
}

// compareLevel is --level as the specs' level it names: "" and "unknown" stay.
func compareLevel(level string) (string, error) {
	if level == "" || level == "unknown" {
		return level, nil
	}
	if known, ok := doccheck.NormalizeLevel(level); ok {
		return known, nil
	}
	return "", fmt.Errorf("unknown level %q: want %s or unknown", level, strings.Join(spectmpl.Levels, ", "))
}

// renderComparison prints one role's groups and what keeps them from a verdict.
func renderComparison(out io.Writer, role string, minSample int, c app.RoleComparison) {
	x := c.Excluded
	left := []string{fmt.Sprintf("%d without a level", x.NoLevel)}
	level := "none"
	if c.Level != "" {
		level = c.Level
		left = append(left, fmt.Sprintf("%d of another level", x.OtherLevel))
	}
	left = append(left, fmt.Sprintf("%d without the split by role and model", x.NoSplit), fmt.Sprintf("%d without this role", x.NoRole))
	total := c.Entered + x.NoLevel + x.OtherLevel + x.NoSplit + x.NoRole
	fmt.Fprintf(out, "Model and effort per role: %s · level: %s\n", role, level)
	fmt.Fprintf(out, "%d of %s entered; left out: %s\n", c.Entered, plural(total, "card"), strings.Join(left, ", "))
	if len(c.Groups) == 0 {
		fmt.Fprintln(out, "No card measured in this role, so there is nothing to compare.")
		return
	}
	fmt.Fprintln(out, "Role cost is in weighted tokens; agent time, rework, critic finding and judge defeat are of the whole card, not of the role.")
	for _, g := range c.Groups {
		renderGroup(out, g)
	}
	if !c.Comparable {
		fmt.Fprintf(out, "Not enough to compare yet: fewer than two model and effort groups have %d cards or more.\n", minSample)
	}
	fmt.Fprintln(out, "The cards were not drawn at random between the models, so a difference can come from the cards.")
}

func renderGroup(out io.Writer, g app.RoleGroup) {
	name := pairName(g.Model, g.Effort, "mixed (no model and effort did 80% of the role)")
	if g.Small {
		name += " (few cards)"
	}
	fmt.Fprintf(out, "%s\n  role cost median %.0f · sum %.0f · %s\n", name, g.Median, g.Sum, plural(g.N, "card"))
	timed := "not measured"
	if t := g.Time; t != nil {
		timed = "median " + cost.FormatDuration(int64(t.Median))
		if t.N < g.N {
			timed += fmt.Sprintf(" (%d of %d cards measured)", t.N, g.N)
		}
	}
	part := func(p *app.RolePart) string {
		if p == nil {
			return "not measured"
		}
		return fmt.Sprintf("%d of %d", p.With, p.Of)
	}
	fmt.Fprintf(out, "  agent time %s\n  rework %s · critic major finding %s · judge defeat %s\n", timed, part(g.Rework), part(g.Critic), part(g.Judge))
}

// pairName writes one model and effort; none is the name of a row with no model.
func pairName(model, effort, none string) string {
	switch {
	case model == "":
		return none
	case effort == "unknown":
		return model + " · unknown effort"
	}
	return model + " · " + effort
}

// renderCombos prints who worked on the card of r: every role, model and
// effort, with the weighted cost and the part of the role (F-0829).
func renderCombos(out io.Writer, r cost.Report, combos []app.CostCombo) {
	if len(combos) == 0 {
		return
	}
	source := "the transcripts"
	if r.Source == "stamp" {
		source = "the stamp"
	}
	unit := "weighted tokens"
	if slices.ContainsFunc(combos, func(c app.CostCombo) bool { return c.Model != "" }) {
		unit += " by each model's weights"
	}
	fmt.Fprintf(out, "Who worked on this card (from %s; %s, share of the role):\n", source, unit)
	for _, c := range combos {
		note := ""
		if c.Model == "" { // no model, no weights of its own
			note = "  (old sum, the same weights for every model)"
		}
		fmt.Fprintf(out, "  %s  %s  %.0f  %.0f%%%s\n", c.Role, pairName(c.Model, c.Effort, "not measured"), c.Weighted, c.Share*100, note)
	}
}
