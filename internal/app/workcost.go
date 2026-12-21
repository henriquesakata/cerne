package app

import (
	"fmt"
	"path/filepath"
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
		Input: r.Counters.Input, CacheCreation: r.Counters.CacheCreation, CacheRead: r.Counters.CacheRead, Output: r.Counters.Output,
		Weighted: cost.Weighted(r.Counters), ByModel: map[string]float64{}, MeasuredAt: now,
	}
	for m, mc := range r.ByModel {
		c.ByModel[m] = cost.Weighted(mc)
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
	return fmt.Sprintf("cost recorded: %d tokens (%.0f weighted), %s", tokens, c.Weighted, active)
}
