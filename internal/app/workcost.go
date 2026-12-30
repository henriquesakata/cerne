package app

import (
	"fmt"
	"github.com/henriquesakata/cerne/internal/models"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// costStaysOnWork mirrors the cost resolver: a work with exactly one
// feature-shaped ref counts on that feature, any other keeps its own cost.
func costStaysOnWork(w store.Work) bool {
	n := 0
	for _, ref := range w.Refs {
		if domain.IsFeatureID(ref) {
			n++
		}
	}
	return n != 1
}

// measureWorkCost reads work id's cost the way the project view does, for the
// close to record (F-0614). A failed or empty read is an explicit Unmeasured
// with its reason, never zero counters, and never stops the close.
func measureWorkCost(repoDir, id string, now time.Time) store.WorkCost {
	r, err := cost.Compute(cost.Inputs{CacheDir: filepath.Dir(repoDir), RepoDir: repoDir, Roots: CostRoots(), CopilotRoots: CopilotCostRoots(), CodexRoots: CodexCostRoots()}, id)
	switch {
	case err != nil:
		return store.WorkCost{MeasuredAt: now, Unmeasured: err.Error()}
	case r.Counters == (cost.Counters{}):
		reason := r.Reason
		if reason == "" {
			reason = "no tokens found in the session transcripts"
		}
		return store.WorkCost{MeasuredAt: now, Unmeasured: reason}
	}
	c := store.WorkCost{
		Input: r.Counters.Input, CacheCreation: r.Counters.CacheCreation, CacheRead: r.Counters.CacheRead, Output: r.Counters.Output, CacheCreation1h: r.Counters.CacheCreation1h,
		ByModel: map[string]float64{}, TokensByModel: map[string]store.TokenCounters{}, MeasuredAt: now,
	}
	p := NewPricer()
	p = sumBy(p, !p.Covers(r.Counters, r.ByModel))
	c.Weighted = p.Sum(r.Counters, r.ByModel)
	for m, mc := range r.ByModel {
		c.ByModel[m] = p.Weigh(m, mc)
		c.TokensByModel[m] = store.TokenCounters(mc)
	}
	if t := r.Timing; t != nil {
		s := t.ActiveSeconds // B-0120: main thread plus subagents, the same base as the tokens
		if t.Sidechain != nil {
			s += t.Sidechain.ActiveSeconds
		}
		c.ActiveSeconds = &s
	}
	if r.Copilot != nil {
		p := r.Copilot.PremiumRequests
		c.PremiumRequests = &p
	}
	return c
}

// workCostLine is the one line a close prints about the cost it recorded.
func workCostLine(c store.WorkCost) string {
	if c.Unmeasured != "" {
		return "cost not measured: " + c.Unmeasured
	}
	tokens := c.Input + c.CacheCreation + c.CacheRead + c.Output
	active := "active time not measured"
	if c.ActiveSeconds != nil {
		active = cost.FormatDuration(*c.ActiveSeconds) + " active"
	}
	line := fmt.Sprintf("cost recorded: %d tokens (%.0f weighted), %s", tokens, c.Weighted, active)
	p := NewPricer()
	for m := range c.TokensByModel {
		p.Weigh(m, cost.Counters{})
	}
	if old := p.Unpriced(); len(old) > 0 {
		line += "; flat weights for " + strings.Join(old, ", ") + ": no weights in the model catalog"
	}
	if noSplit(p, &c) {
		line += "; flat weights: some tokens have no model named for them"
	}
	return line
}

// workWeighted is a recorded work cost as it reads today: summed again from
// its split by model, or the stored number, which is by the flat weights (old)
// — a work closed before F-0776 has no split.
func workWeighted(p *cost.Pricer, c *store.WorkCost) (total float64, byModel map[string]float64, old bool) {
	if len(c.TokensByModel) == 0 {
		return c.Weighted, c.ByModel, c.Unmeasured == ""
	}
	split := make(map[string]cost.Counters, len(c.TokensByModel))
	for m, t := range c.TokensByModel {
		split[m] = cost.Counters(t)
	}
	all := cost.Counters{Input: c.Input, CacheCreation: c.CacheCreation, CacheRead: c.CacheRead, Output: c.Output, CacheCreation1h: c.CacheCreation1h}
	return p.Sum(all, split), p.ByModel(all, split), p.IsFlat() || !p.Covers(all, split)
}

// noSplit reports a recorded cost whose tokens are not all split by model, so
// it is in the old sum.
func noSplit(p *cost.Pricer, c *store.WorkCost) bool {
	split := make(map[string]cost.Counters, len(c.TokensByModel))
	for m, t := range c.TokensByModel {
		split[m] = cost.Counters(t)
	}
	all := cost.Counters{Input: c.Input, CacheCreation: c.CacheCreation, CacheRead: c.CacheRead, Output: c.Output, CacheCreation1h: c.CacheCreation1h}
	return len(split) == 0 || !p.Covers(all, split)
}

// worksSums is the pricer the costs of ws are summed by — the flat one when a
// measured one has no split by model (F-0776) — and the weights it applied to
// them and to the models of the API passes beside them.
func worksSums(ws []*store.WorkCost, apiModels []string) (*cost.Pricer, []models.ModelWeights) {
	p, old := NewPricer(), false
	for _, c := range ws {
		old = old || (c.Unmeasured == "" && noSplit(p, c))
		for m := range c.ByModel {
			if m != "unknown" {
				p.Weigh(m, cost.Counters{})
			}
		}
	}
	for _, m := range apiModels {
		p.Weigh(m, cost.Counters{})
	}
	return sumBy(p, old), p.Applied(old)
}
