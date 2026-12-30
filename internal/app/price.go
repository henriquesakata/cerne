package app

import (
	"slices"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/project"
)

// The parts of a card's cost that older stamps do not split by model, so they
// keep the flat weights (F-0776).
const (
	oldRoles        = "roles"
	oldEfforts      = "efforts"
	oldUnattributed = "unattributed"
)

// NewPricer prices by the user's model catalog, the embedded one when the
// global file is absent or unusable.
func NewPricer() *cost.Pricer {
	cat := models.Baseline()
	if dir, err := project.ConfigDir(); err == nil {
		cat, _ = models.Load(dir)
	}
	return cost.NewPricer(cat)
}

// weighParts sums each part of one breakdown. All by the models' weights, or —
// when one of them has no split by model — all by the flat ones (old), so the
// parts of a breakdown are always in one unit.
func weighParts(p *cost.Pricer, parts map[string]cost.Counters, split map[string]map[string]cost.Counters) (out map[string]float64, old bool) {
	for k, c := range parts {
		old = old || !p.Covers(c, split[k])
	}
	out = make(map[string]float64, len(parts))
	for k, c := range parts {
		if old {
			out[k] = cost.OldWeighted(c)
		} else {
			out[k] = p.Sum(c, split[k])
		}
	}
	return out, old
}

// sumBy is p, or its flat twin when the set it sums has a number in the old sum.
func sumBy(p *cost.Pricer, old bool) *cost.Pricer {
	if old {
		return p.Flat()
	}
	return p
}

// appliedWeights lists what a set of models was summed by, p having priced
// every one of them: each one's weights, or, for a set summed flat, only the
// models with no weights — the others' were not applied.
func appliedWeights(p *cost.Pricer, flat bool) []models.ModelWeights {
	out := p.Weights()
	if flat {
		out = slices.DeleteFunc(out, func(w models.ModelWeights) bool { return !w.Old })
	}
	return out
}
