package app

import (
	"cmp"
	"slices"

	"github.com/henriquesakata/cerne/internal/cost"
)

// CostFlow is where each model spent: the cards that entered, their cost by
// each model's own weight, and one row per model, role and level, the costliest
// first (F-0836).
type CostFlow struct {
	Cards    int           `json:"cards"`
	Weighted float64       `json:"weighted"`
	Rows     []CostFlowRow `json:"rows"`
}

// CostFlowRow is what one model cost in one role on the cards of one level.
type CostFlowRow struct {
	Model    string  `json:"model"`
	Role     string  `json:"role"`
	Level    string  `json:"level"` // "" with no level
	Weighted float64 `json:"weighted"`
	Cards    int     `json:"cards"`
}

// costFlow adds up the cards of fs that have every role split by model; a card
// with one that is not, or with no role, stays out whole, so that the columns
// of the chart add up to the same.
func costFlow(fs []CostFeature, reports map[string]cost.Report) CostFlow {
	p, out := NewPricer(), CostFlow{Rows: []CostFlowRow{}}
	at := map[CostFlowRow]int{} // model, role and level → its place in Rows
	for _, f := range fs {
		combos := slices.DeleteFunc(RoleCombos(reports[f.ID], p), func(c CostCombo) bool { return c.Weighted == 0 })
		if len(combos) == 0 || slices.ContainsFunc(combos, func(c CostCombo) bool { return c.Model == "" }) {
			continue
		}
		out.Cards++
		seen := map[int]bool{}
		for _, c := range combos {
			key := CostFlowRow{Model: c.Model, Role: c.Role, Level: f.Level}
			i, ok := at[key]
			if !ok {
				i = len(out.Rows)
				at[key], out.Rows = i, append(out.Rows, key)
			}
			out.Rows[i].Weighted += c.Weighted
			if !seen[i] { // two efforts of a model are one card
				seen[i] = true
				out.Rows[i].Cards++
			}
		}
	}
	slices.SortFunc(out.Rows, func(a, b CostFlowRow) int {
		return cmp.Or(cmp.Compare(b.Weighted, a.Weighted), cmp.Compare(a.Model, b.Model), cmp.Compare(a.Role, b.Role), cmp.Compare(a.Level, b.Level))
	})
	for _, r := range out.Rows {
		out.Weighted += r.Weighted
	}
	return out
}
