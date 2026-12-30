package app

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/store"
)

// WorkCostRow is one closed work of the works costs tab (F-0614).
type WorkCostRow struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Actor         string   `json:"actor"`
	StartedAt     string   `json:"started_at"`
	EndedAt       string   `json:"ended_at"`
	State         string   `json:"state"`
	Refs          []string `json:"refs"`
	ActiveSeconds *int64   `json:"active_seconds"`
	Weighted      float64  `json:"weighted"`
	// OldSum: the work has no split by model, so Weighted is the stored number,
	// by the flat weights (F-0776).
	OldSum      bool   `json:"old_sum,omitempty"`
	Tokens      int64  `json:"tokens"`
	Unmeasured  string `json:"unmeasured,omitempty"`
	Model       string `json:"model,omitempty"`
	DreamShared bool   `json:"dream_shared,omitempty"`
	// Dream is the types of the dreaming passes the work carried (F-0731),
	// comma-separated; a pass an API answered is a row of its own, with no id.
	Dream string `json:"dream,omitempty"`
	// WeightedByModel splits Weighted by model (F-0706); null without a split.
	WeightedByModel map[string]float64 `json:"weighted_by_model"`
}

// WorkCostsReport is what the costs screen's Works tab shows.
type WorkCostsReport struct {
	Since         string        `json:"since"`
	Until         string        `json:"until"`
	Works         []WorkCostRow `json:"works"`
	Weighted      float64       `json:"weighted"`
	Tokens        int64         `json:"tokens"`
	ActiveSeconds int64         `json:"active_seconds"`
	Closed        int           `json:"closed"`   // works closed in the period whose cost stays on themselves
	Measured      int           `json:"measured"` // of those, with a recorded cost
	// ModelWeights are those of the works' models; in the flat sum only the
	// models with no weights, which names them (F-0776).
	ModelWeights []models.ModelWeights `json:"model_weights,omitempty"`
	// OldSum counts the listed works whose number is by the flat weights.
	OldSum int `json:"old_sum,omitempty"`
	// Models names every model of the project's works, in or out of the period,
	// by first use: a model's place, and so its colour, never moves (F-0706).
	Models []string `json:"models"`
}

// WorkCosts lists the works closed in [since, until] (UTC days, inclusive), newest first.
func WorkCosts(repoDir string, since, until time.Time) (WorkCostsReport, error) {
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return WorkCostsReport{}, err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return WorkCostsReport{}, err
	}
	passes := dreamGroups(events)
	dreamed := map[string][]string{} // work -> the types of the passes it carried
	own := map[string]bool{}         // works a pass opened for itself
	for _, c := range passes {
		own[c.ownWork()] = true
		if on := c[len(c)-1].Payload["work"]; on != "" && !slices.Contains(dreamed[on], c.kind()) {
			dreamed[on] = append(dreamed[on], c.kind())
		}
	}
	rep := WorkCostsReport{Since: since.Format(time.DateOnly), Until: until.Format(time.DateOnly), Works: []WorkCostRow{}, Models: []string{}}
	to := until.AddDate(0, 0, 1)
	slices.SortFunc(works, func(a, b store.Work) int { return workEnd(b).Compare(workEnd(a)) })
	for _, w := range slices.Backward(works) {
		if w.Cost == nil || !costStaysOnWork(w) {
			continue
		}
		for _, model := range slices.Sorted(maps.Keys(w.Cost.ByModel)) {
			if model != "unknown" && !slices.Contains(rep.Models, model) {
				rep.Models = append(rep.Models, model)
			}
		}
	}
	listed := closedWorks(works, since, to)
	pricer, weights := worksSums(recordedCosts(listed), passModels(passes, since, to))
	rep.ModelWeights = weights
	for _, w := range listed {
		rep.Closed++
		c := w.Cost
		if c == nil {
			continue // closed before the cost was recorded: counted, not listed
		}
		row := workRow(pricer, w, dreamed[w.ID], own[w.ID])
		rep.OldSum += count(c.Unmeasured == "" && noSplit(pricer, c))
		if c.Unmeasured == "" {
			rep.Measured++
			rep.Weighted += row.Weighted
			rep.Tokens += row.Tokens
			if c.ActiveSeconds != nil {
				rep.ActiveSeconds += *c.ActiveSeconds
			}
		}
		rep.Works = append(rep.Works, row)
	}
	for _, p := range slices.Backward(passes) {
		last := p[len(p)-1]
		got, api := apiCost(pricer, last)
		if !api {
			continue
		}
		if got.Model != "" && !slices.Contains(rep.Models, got.Model) {
			rep.Models = append(rep.Models, got.Model)
		}
		if at := p[0].At; at.Before(since) || !at.Before(to) {
			continue
		}
		at := p[0].At.UTC().Format(time.RFC3339)
		row := WorkCostRow{Actor: last.Actor, State: string(domain.WorkDone), Refs: []string{}, StartedAt: at, EndedAt: at,
			Weighted: got.Weighted, OldSum: got.OldSum, Tokens: got.Tokens, Unmeasured: got.Reason, Dream: p.kind(), Model: got.Model}
		if got.Model != "" {
			row.WeightedByModel = map[string]float64{got.Model: got.Weighted}
		}
		rep.Closed++
		if got.State == dreamMeasured {
			rep.Measured++
		}
		rep.Weighted += got.Weighted
		rep.Tokens += got.Tokens
		rep.Works = append(rep.Works, row)
	}
	return rep, nil
}

// closedWorks are the works the list counts: closed in [since, to), their
// cost their own.
func closedWorks(works []store.Work, since, to time.Time) []store.Work {
	return slices.DeleteFunc(slices.Clone(works), func(w store.Work) bool {
		closed := w.State == domain.WorkDone || w.State == domain.WorkAbandoned
		end := workEnd(w)
		return !closed || end.Before(since) || !end.Before(to) || !costStaysOnWork(w)
	})
}

// recordedCosts are the costs ws recorded at close.
func recordedCosts(ws []store.Work) []*store.WorkCost {
	var out []*store.WorkCost
	for _, w := range ws {
		if w.Cost != nil {
			out = append(out, w.Cost)
		}
	}
	return out
}

// passModels are the models of the API passes collected in [since, to).
func passModels(passes []dreamCollections, since, to time.Time) []string {
	var out []string
	for _, p := range passes {
		at, model := p[0].At, p[len(p)-1].Payload["model"]
		if model != "" && !at.Before(since) && at.Before(to) {
			out = append(out, model)
		}
	}
	return out
}

// workRow is the row of closed work w, which carried the dreamed pass types and
// was or was not opened by a pass (own).
func workRow(pricer *cost.Pricer, w store.Work, dreamed []string, own bool) WorkCostRow {
	c := w.Cost
	weighted, byModel, old := workWeighted(pricer, c)
	return WorkCostRow{ID: w.ID, Title: w.Title, Actor: w.Actor, State: string(w.State), Refs: append([]string{}, w.Refs...),
		StartedAt: w.CreatedAt.UTC().Format(time.RFC3339), EndedAt: workEnd(w).UTC().Format(time.RFC3339),
		ActiveSeconds: c.ActiveSeconds, Weighted: weighted, OldSum: old, WeightedByModel: byModel, Unmeasured: c.Unmeasured,
		Tokens: c.Input + c.CacheCreation + c.CacheRead + c.Output, Dream: strings.Join(dreamed, ","), DreamShared: dreamed != nil && !own}
}

// workEnd is when a closed work ended. A recorded cost dates the close;
// UpdatedAt moves with any later write.
func workEnd(w store.Work) time.Time {
	if w.Cost != nil {
		return w.Cost.MeasuredAt
	}
	return w.UpdatedAt
}
