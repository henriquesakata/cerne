package cost

import (
	"cmp"
	"maps"
	"slices"

	"github.com/henriquesakata/cerne/internal/models"
)

// Pricer sums counters with each model's own weights (F-0776) and remembers
// which weights it applied, for the output to show.
type Pricer struct {
	cat  models.Catalog
	used map[string]models.ModelWeights
	flat bool
}

// NewPricer prices by cat.
func NewPricer(cat models.Catalog) *Pricer {
	return &Pricer{cat: cat, used: map[string]models.ModelWeights{}}
}

// Flat is a pricer that sums every model by the flat weights: a set with one
// number in the old sum is summed by it, all of it, so that no total, median,
// chart or comparison adds the two sums (F-0776).
func (p *Pricer) Flat() *Pricer {
	return &Pricer{cat: p.cat, used: map[string]models.ModelWeights{}, flat: true}
}

// IsFlat reports whether p is the pricer of the old sum.
func (p *Pricer) IsFlat() bool { return p.flat }

// of is the weights of model, today's flat ones when the catalog has none.
func (p *Pricer) of(model string) models.Weights {
	if u, ok := p.used[model]; ok {
		return u.Weights
	}
	w, ok := p.cat.WeightsOf(model)
	if !ok || p.flat {
		w = models.OldWeights()
	}
	p.used[model] = models.ModelWeights{Model: model, Weights: w, Old: !ok}
	return w
}

// Weigh is c, spent by model, in weighted tokens.
func (p *Pricer) Weigh(model string, c Counters) float64 { return weigh(p.of(model), c) }

// OldWeighted is c by the flat weights every model had before F-0776: the sum
// of a number with no split by model.
func OldWeighted(c Counters) float64 { return weigh(models.OldWeights(), c) }

func weigh(w models.Weights, c Counters) float64 {
	return w.Sum(c.Input, c.CacheCreation, c.CacheCreation1h, c.CacheRead, c.Output)
}

// unsplit is the model key of the tokens no split by model covers.
const unsplit = "unknown"

// holding is the pricer total is summed by: p, or the flat one when byModel
// leaves some of it over — one number is never part in each sum (F-0776).
func (p *Pricer) holding(total Counters, byModel map[string]Counters) *Pricer {
	if p.flat || p.Covers(total, byModel) {
		return p
	}
	for m := range byModel {
		p.of(m) // still named when it has no weights
	}
	return p.Flat()
}

// ByModel is each model's weighted part of total; what byModel does not cover
// is "unknown". A split that leaves tokens over is flat, every part of it.
func (p *Pricer) ByModel(total Counters, byModel map[string]Counters) map[string]float64 {
	out := make(map[string]float64, len(byModel)+1)
	rest, q := total, p.holding(total, byModel)
	for m, c := range byModel {
		out[m] = q.Weigh(m, c)
		rest = rest.sub(c)
	}
	if rest != (Counters{}) || len(byModel) == 0 {
		out[unsplit] += OldWeighted(rest)
	}
	return out
}

// Sum weighs total: each model's part by its own weights, or, when byModel
// does not cover it, all of it by the flat ones.
func (p *Pricer) Sum(total Counters, byModel map[string]Counters) float64 {
	parts := p.ByModel(total, byModel)
	var v float64
	for _, m := range slices.Sorted(maps.Keys(parts)) { // one order, so two reads sum the same
		v += parts[m]
	}
	return v
}

// ByType is Sum of total split by counter.
func (p *Pricer) ByType(total Counters, byModel map[string]Counters) map[string]float64 {
	only := map[string]func(Counters) Counters{
		"input": func(c Counters) Counters { return Counters{Input: c.Input} },
		"cache_creation": func(c Counters) Counters {
			return Counters{CacheCreation: c.CacheCreation, CacheCreation1h: c.CacheCreation1h}
		},
		"cache_read": func(c Counters) Counters { return Counters{CacheRead: c.CacheRead} },
		"output":     func(c Counters) Counters { return Counters{Output: c.Output} },
	}
	out, q := make(map[string]float64, len(only)), p.holding(total, byModel)
	for key, pick := range only {
		parts := make(map[string]Counters, len(byModel))
		for m, c := range byModel {
			parts[m] = pick(c)
		}
		out[key] = q.Sum(pick(total), parts)
	}
	return out
}

// Covers reports whether byModel splits all of part.
func (p *Pricer) Covers(part Counters, byModel map[string]Counters) bool {
	for _, c := range byModel {
		part = part.sub(c)
	}
	return part == (Counters{})
}

// Applied lists what a set was summed by, p having priced every model of it:
// each model's weights, or, for a set summed flat, only the models with no
// weights — the others' were not applied.
func (p *Pricer) Applied(flat bool) []models.ModelWeights {
	out := p.Weights()
	if flat {
		out = slices.DeleteFunc(out, func(w models.ModelWeights) bool { return !w.Old })
	}
	return out
}

// Unpriced names the models weighed by the old weights.
func (p *Pricer) Unpriced() []string {
	var out []string
	for _, w := range p.Weights() {
		if w.Old {
			out = append(out, w.Model)
		}
	}
	return out
}

// Weights are the weights applied so far, by model.
func (p *Pricer) Weights() []models.ModelWeights {
	out := []models.ModelWeights{}
	for _, w := range p.used {
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b models.ModelWeights) int { return cmp.Compare(a.Model, b.Model) })
	return out
}

// Price weighs the report's total, own and children alike for an epic: in the
// flat sum, all of it, when a split leaves tokens over.
func (r *Report) Price(p *Pricer) {
	var rest Counters
	var children map[string]Counters
	if r.Total != nil {
		rest = r.Total.sub(r.Counters)
		if r.Children != nil {
			children = r.Children.ByModel
		}
	}
	own, theirs := p.Sum(r.Counters, r.ByModel), p.Sum(rest, children)
	r.OldSum = !p.Covers(r.Counters, r.ByModel) || !p.Covers(rest, children)
	if r.OldSum {
		own, theirs = OldWeighted(r.Counters), OldWeighted(rest)
	}
	r.Weighted = own + theirs
	r.Weights, r.WithoutWeights = p.Applied(r.OldSum), p.Unpriced()
}

// addModel folds c, spent by model, into the split of key.
func addModel(m map[string]map[string]Counters, key, model string, c Counters) map[string]map[string]Counters {
	if m == nil {
		m = map[string]map[string]Counters{}
	}
	if m[key] == nil {
		m[key] = map[string]Counters{}
	}
	m[key][model] = m[key][model].add(c)
	return m
}

// addSplit folds the split from into into.
func addSplit(into, from map[string]map[string]Counters) map[string]map[string]Counters {
	for key, models := range from {
		for model, c := range models {
			into = addModel(into, key, model, c)
		}
	}
	return into
}

// unknownSplit gives the "unknown" part of a breakdown its split by model:
// what the other parts leave of each model. A breakdown whose other parts are
// not all split has none, so it reads by the old weights.
func unknownSplit(parts map[string]Counters, split map[string]map[string]Counters, byModel map[string]Counters) {
	if _, ok := parts["unknown"]; !ok || split == nil {
		return
	}
	rest := map[string]Counters{}
	for m, c := range byModel {
		rest[m] = c
	}
	for key, models := range split {
		if key == "unknown" {
			return
		}
		for m, c := range models {
			rest[m] = rest[m].sub(c)
		}
	}
	for m, c := range rest {
		if c == (Counters{}) {
			delete(rest, m)
		}
	}
	split["unknown"] = rest
}
