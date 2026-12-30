package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// ProcessPerf collects the process panel (F-0321) from the backend clone at
// repoDir and computes it: one sample per entity with a feature.completed
// (dated by the first), from its result's own cost anchor and Gauntlet record;
// the fixes links as escaped defects; decisions with facet process and
// component metric, in any state, as markers. A delivery with no anchor (or an
// all-zero one) is excluded and counted. Read-only. now decides the pending
// escaped guard.
// ponytail: reads every completed result per call (~600 small files on a large project); an index if the panel gets slow.
func ProcessPerf(repoDir string, now time.Time) (stats.ProcessReport, error) {
	p := NewPricer()
	samples, markers, err := processSamples(repoDir, p)
	if err != nil {
		return stats.ProcessReport{}, err
	}
	r := stats.ComputeProcess(samples, markers, now)
	r.Weights = p.Weights()
	return r, nil
}

// reworkOf counts the cycle events of every card in one pass (F-0690): an
// amendment is a doc_edited with a reason, a reversal a feature.reverted, a
// renewed approval every feature.approved after the first. A card with no
// feature.created is absent (a legacy import, out of the series).
func reworkOf(events []domain.Event) map[string]*stats.Rework {
	out := map[string]*stats.Rework{}
	approved := map[string]int{}
	for _, ev := range events {
		if ev.Type == "feature.created" {
			out[ev.EntityID] = &stats.Rework{Amendments: map[string]int{}}
		}
	}
	for _, ev := range events {
		w := out[ev.EntityID]
		if w == nil {
			continue
		}
		switch ev.Type {
		case "feature.doc_edited":
			if r := ev.Payload["reason"]; r != "" && !cost.BookkeepingReason(r) {
				doc := ev.Payload["doc"]
				if !slices.Contains([]string{"spec", "plan", "result"}, doc) {
					doc = "other"
				}
				w.Amendments[doc]++
			}
		case "feature.reverted":
			w.Reverts++
		case "feature.approved":
			if approved[ev.EntityID]++; approved[ev.EntityID] > 1 {
				w.Renewed++
			}
		}
	}
	return out
}

// processSamples is samplesFrom over the backend clone at repoDir.
func processSamples(repoDir string, p *cost.Pricer) ([]stats.ProcessSample, []stats.Marker, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, nil, err
	}
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, nil, err
	}
	return samplesFrom(repoDir, events, feats, nil, p)
}

// samplesFrom builds the panel's samples and markers from events and features
// already read, for a caller that needs both for more than the panel (F-0708),
// weighing each delivery with p. A non-nil bodies keeps each result it reads,
// for that caller to parse its cost from.
func samplesFrom(repoDir string, events []domain.Event, feats []store.Feature, bodies map[string][]byte, p *cost.Pricer) ([]stats.ProcessSample, []stats.Marker, error) {
	rework := reworkOf(events)
	ids, completed := completions(events)
	fixes := map[string][]time.Time{}
	epic := map[string]bool{}
	facets := map[string][]string{}
	for _, f := range feats {
		facets[f.ID] = f.Facets
		if f.Parent != "" {
			epic[f.Parent] = true
		}
		// A rejected or superseded "fix" (not a bug after all) is no escaped
		// defect of what it named (C16).
		if f.Fixes != "" && f.State != domain.StateRejected && f.State != domain.StateSuperseded {
			fixes[f.Fixes] = append(fixes[f.Fixes], f.CreatedAt)
		}
	}
	decs, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil, nil, err
	}
	markers := processMarkers(decs)
	var samples []stats.ProcessSample
	for _, id := range ids {
		w := rework[id]
		if w != nil {
			w.Facets = facets[id]
			spec, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "spec.md"))
			w.Level, _ = doccheck.SpecLevel(spec)
		}
		if epic[id] { // its own anchor is orchestration only: out, counted (C12)
			samples = append(samples, stats.ProcessSample{ID: id, CompletedAt: completed[id], Excluded: "epic", Rework: w})
			continue
		}
		body, err := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf("process panel: read the result of %s: %w", id, err)
		}
		if bodies != nil {
			bodies[id] = body
		}
		r, ok := cost.AnchorReport(string(body))
		has, derrotas := lint.GauntletRounds(body)
		if !ok || r.Counters == (cost.Counters{}) {
			// the panel's guard reads sampled deliveries only; the dashboard
			// counts the record of this one too (F-0708)
			samples = append(samples, stats.ProcessSample{ID: id, CompletedAt: completed[id], Excluded: "no_cost", Rework: w, HasGauntlet: has, Returned: derrotas > 0, Fixes: fixes[id]})
			continue
		}
		samples = append(samples, costSample(p, r, stats.ProcessSample{
			ID: id, CompletedAt: completed[id], HasGauntlet: has, Returned: derrotas > 0, Fixes: fixes[id], Rework: w,
		}))
	}
	return samples, markers, nil
}

// costSample puts on s the counters of its stamp r, and their sums by the
// models' weights where the stamp splits them by model (F-0776).
func costSample(p *cost.Pricer, r cost.Report, s stats.ProcessSample) stats.ProcessSample {
	c, u := r.Counters, r.Unattributed
	s.Raw = [4]int64{c.Input, c.CacheCreation, c.CacheRead, c.Output}
	s.Unattributed = [4]int64{u.Input, u.CacheCreation, u.CacheRead, u.Output}
	if p.Covers(c, r.ByModel) {
		v := p.Sum(c, r.ByModel)
		s.Priced = &v
	}
	if p.Covers(u, r.UnattributedByModel) {
		v := p.Sum(u, r.UnattributedByModel)
		s.UnattributedPriced = &v
	}
	return s
}

// processMarkers is the process changes: decisions with facet process and
// component metric, in any state.
func processMarkers(decs []store.Decision) []stats.Marker {
	var markers []stats.Marker
	for _, d := range decs {
		if slices.Contains(d.Facets, "process") && slices.Contains(d.Components, "metric") {
			markers = append(markers, stats.Marker{ID: d.ID, Title: d.Title, At: d.CreatedAt})
		}
	}
	return markers
}
