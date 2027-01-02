package app

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrNoCostStamped: the feature exists but its result carries no cost anchor —
// the costs screen shows only measured data (F-0391).
var ErrNoCostStamped = errors.New("no cost stamped")

// costsDefaultDays is the costs screen's default period: the last 8 weeks,
// today included.
const costsDefaultDays = 56

// DefaultCostsPeriod is that period at now, for the screen and `cost compare`.
func DefaultCostsPeriod(now time.Time) (since, until time.Time) {
	until = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return until.AddDate(0, 0, 1-costsDefaultDays), until
}

// CostsQuery is the costs screen's period — [Since, Until], whole UTC days —
// and its filters; "" keeps every value, "unknown" picks the features with no
// level or no effort, measured or declared.
type CostsQuery struct {
	Since, Until                 time.Time
	Level, Model, Vendor, Effort string
}

// CostFeature is one delivered feature with a stamped cost (F-0391).
type CostFeature struct {
	ID               string                   `json:"id"`
	Title            string                   `json:"title"`
	Level            string                   `json:"level"` // leve | padrão | avançado; "" with no level line
	State            domain.FeatureState      `json:"state"`
	CompletedAt      time.Time                `json:"completed_at,omitzero"` // the first feature.completed; omitted with none
	Weighted         float64                  `json:"weighted"`
	Tokens           cost.Counters            `json:"tokens"`
	ByRole           map[string]cost.Counters `json:"by_role"`
	ByModel          map[string]cost.Counters `json:"by_model"`
	ByEffort         map[string]cost.Counters `json:"by_effort"`          // measured in the transcripts (B-0024); empty in older anchors
	WeightedByRole   map[string]float64       `json:"weighted_by_role"`   // no role breakdown: all of it "unknown"
	WeightedByModel  map[string]float64       `json:"weighted_by_model"`  // no model breakdown: all of it "unknown"
	WeightedByEffort map[string]float64       `json:"weighted_by_effort"` // no effort breakdown: all of it "unknown"
	// OldSum names the breakdowns the stamp does not split by model, so they
	// keep the flat weights: "roles", "efforts", "unattributed" (F-0776).
	OldSum []string `json:"old_sum,omitempty"`
	// OldTotal: not every token is split by model, so the total and everything
	// under it is by the flat weights. WeightedFlat is that sum of any card, for
	// a comparison with one in it (F-0776).
	OldTotal      bool     `json:"old_total,omitempty"`
	WeightedFlat  float64  `json:"weighted_flat"`
	GauntletShare *float64 `json:"gauntlet_share"` // critic + judge over the whole; null with no role breakdown
	HasGauntlet   bool     `json:"has_gauntlet"`
	Rounds        int      `json:"rounds"`
	Defeats       int      `json:"defeats"`
	// Efforts: the measured efforts, heaviest first; with none measured, the
	// one the result's Agente line declares (F-0279); else empty.
	Efforts      []string            `json:"efforts"`
	ModelEfforts map[string][]string `json:"model_efforts"` // measured: model → its efforts; empty otherwise
	EffortSource string              `json:"effort_source"` // measured | declared | unknown
	Vendors      []string            `json:"vendors"`
	// Time is the agent's active time from the stamped anchor (F-0528); null
	// for a stamp from before it existed — not measured, never zero.
	Time *cost.Timing `json:"time"`
	// CacheRate is cache_read over everything that went in (F-0686); null with
	// nothing in — never zero.
	CacheRate *float64 `json:"cache_rate"`
	// Critic sums the critic's passes over the card (F-0688); null with no
	// gauntlet.critic_pass event — no record, never zero.
	Critic *CostCritic `json:"critic"`
	// Interventions is the typed messages plus the interruptions of the stamped
	// anchor (F-0687): the column; null for a stamp from before — not measured,
	// never zero. The detail's report carries the whole friction block.
	Interventions *int `json:"interventions"`
}

// CostCritic is a card's critic findings: the passes and the majors, and how
// each major ended (F-0688).
type CostCritic struct {
	Passes  int `json:"passes"`
	Majors  int `json:"majors"`
	Fixed   int `json:"fixed"`
	Refuted int `json:"refuted"`
	Limits  int `json:"limits"`
}

// CostWeek is one ISO week (UTC) of the filtered features.
type CostWeek struct {
	Week   string    `json:"week"`  // "2026-W45"
	Start  time.Time `json:"start"` // Monday 00:00 UTC
	Median float64   `json:"median"`
	Mean   float64   `json:"mean"`
	N      int       `json:"n"`
}

// CostCoverage says how much of the period the numbers see: the deliveries,
// those with a stamped cost (epics out, counted), and — over the stamped —
// how many carry each filter's datum.
type CostCoverage struct {
	Delivered int `json:"delivered"`
	Stamped   int `json:"stamped"`
	Epics     int `json:"epics"`
	Level     int `json:"level"`
	Model     int `json:"model"`
	Effort    int `json:"effort"`
	Vendor    int `json:"vendor"`
	Roles     int `json:"roles"`
	Matched   int `json:"matched"` // after the filters
}

// CostOption is a filter value present in the period, with its count.
type CostOption struct {
	Value string `json:"value"`
	N     int    `json:"n"`
}

// CostOptions are the values each filter offers: only what the period's
// stamped features hold, so a vendor with no data is never offered.
type CostOptions struct {
	Levels  []CostOption `json:"levels"`
	Models  []CostOption `json:"models"`
	Vendors []CostOption `json:"vendors"`
	Efforts []CostOption `json:"efforts"`
}

// CostUnstamped is a delivery of the period with no stamped cost (F-0703).
type CostUnstamped struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// CostTool is one tool's sum over the filtered cards (F-0685).
type CostTool struct {
	Name   string `json:"name"`
	Calls  int    `json:"calls"`
	Failed int    `json:"failed"`
	Bytes  int64  `json:"bytes"`
	Images int    `json:"images"`
}

// CostsTools is the period's tool calls (F-0685): the most called tools over
// the cards the filters keep, and how many of those cards carry no measure —
// stamped before it existed, or from another harness — so the sum never reads
// as complete when it is not.
type CostsTools struct {
	Measured    int        `json:"measured"`
	NotMeasured int        `json:"not_measured"`
	Top         []CostTool `json:"top"`
}

// topTools is how many tools the period's block lists.
const topTools = 10

// CostsReport is the costs screen (F-0391).
type CostsReport struct {
	Since string `json:"since"`
	Until string `json:"until"`
	// ModelWeights are the weights of the models of the listed cards (F-0776).
	ModelWeights []models.ModelWeights `json:"model_weights"`
	// RolesOldSum: a listed card has no role split by model, so every role
	// part of the list is by the flat weights.
	OldSum      bool                 `json:"old_sum,omitempty"` // every total is by the flat weights (F-0776)
	RolesOldSum bool                 `json:"roles_old_sum,omitempty"`
	Mean        float64              `json:"mean"`
	Median      float64              `json:"median"`
	Features    []CostFeature        `json:"features"`
	Weeks       []CostWeek           `json:"weeks"`
	Roles       map[string]float64   `json:"roles"`
	Markers     []stats.MarkerReport `json:"markers"`
	MinSample   int                  `json:"min_sample"`
	GuardLevel  float64              `json:"guard_level"`
	Coverage    CostCoverage         `json:"coverage"`
	Options     CostOptions          `json:"options"`
	Tools       CostsTools           `json:"tools"` // F-0685: the top tools of the filtered cards
	// CacheRateMedian: the median rate of the filtered cards that have one (F-0686); null with none.
	CacheRateMedian *float64 `json:"cache_rate_median"`
	// The median of the critic's majors per level and per component over the
	// filtered cards with a record (F-0688); "unknown" is no level / no component.
	CriticByLevel     []CostCriticCut `json:"critic_by_level"`
	CriticByComponent []CostCriticCut `json:"critic_by_component"`
	// Unstamped: the period's deliveries with no stamped cost, epics out,
	// before the filters: delivered − epics − stamped of them (F-0703).
	Unstamped []CostUnstamped `json:"unstamped"`
	// RoleModels: per role, what each model and effort cost (F-0829).
	RoleModels map[string]RoleComparison `json:"role_models"`
	Flow       CostFlow                  `json:"flow"` // F-0836
}

// CostCriticCut is one level's or component's median of majors over the N
// cards with a record (F-0688).
type CostCriticCut struct {
	Value  string  `json:"value"`
	N      int     `json:"n"`
	Majors int     `json:"majors"` // the sum over the cut's cards, each counted once
	Median float64 `json:"median"`
}

// CostDetail is one feature's cost: the row, the stamped report and the rounds.
type CostDetail struct {
	CostFeature
	Report    cost.Report         `json:"report"`
	RoundList []lint.RoundOutcome `json:"round_list"`
	// WriteProviders: who drafted the feature's documents (F-0375) — not who
	// spent the tokens, so never a vendor of the cost.
	WriteProviders []string `json:"write_providers"`
	// The cache rate per model and per role (F-0686); null where nothing went in.
	CacheRateByModel map[string]*float64 `json:"cache_rate_by_model"`
	CacheRateByRole  map[string]*float64 `json:"cache_rate_by_role"`
	// CriticPasses: each pass with the texts of its dispositions (F-0688); empty with no record.
	CriticPasses []gauntlet.CriticPass `json:"critic_passes"`
	// Rework: the card's cycle rework by the process panel's own rule (F-0691);
	// null with no feature.created (not measured), a measured zero otherwise.
	Rework *CostRework `json:"rework"`
	// WeightedUnattributed: what the card's sessions spent outside any binding,
	// by the card's own weights (F-0705); never part of Weighted.
	WeightedUnattributed float64 `json:"weighted_unattributed"`
	// The weights the card's sums applied, and its total by token type (F-0776).
	ModelWeights   []models.ModelWeights `json:"model_weights"`
	WeightedByType map[string]float64    `json:"weighted_by_type"`
	// Combos: every role, model and effort that worked on the card (F-0829).
	Combos []CostCombo `json:"combos"`
}

// CostRework is stats.Rework as the detail's JSON (F-0691).
type CostRework struct {
	Amendments map[string]int `json:"amendments"`
	Reverts    int            `json:"reverts"`
	Renewed    int            `json:"renewed"`
	Total      int            `json:"total"`
}

func costReworkOf(r *stats.Rework) *CostRework {
	if r == nil {
		return nil
	}
	return &CostRework{Amendments: r.Amendments, Reverts: r.Reverts, Renewed: r.Renewed, Total: r.Total()}
}

// Costs builds the costs screen (F-0391) from the backend clone at repoDir:
// the features first completed in the period whose result carries a non-zero
// cost anchor (an epic's own anchor is orchestration only: out, counted — the
// process panel's rules), narrowed by the filters, with their weekly series,
// role composition and the process panel's markers inside the period. The
// options and the coverage are the period's, before the filters. Read-only:
// the anchors and the specs, never a transcript.
func Costs(repoDir string, q CostsQuery, now time.Time) (CostsReport, error) {
	from, to := q.Since, q.Until.AddDate(0, 0, 1)
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return CostsReport{}, err
	}
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return CostsReport{}, err
	}
	byID, epic := map[string]store.Feature{}, map[string]bool{}
	for _, f := range feats {
		byID[f.ID] = f
		if f.Parent != "" {
			epic[f.Parent] = true
		}
	}
	rep := CostsReport{Since: q.Since.Format(time.DateOnly), Until: q.Until.Format(time.DateOnly),
		Features: []CostFeature{}, Weeks: []CostWeek{}, Roles: map[string]float64{}, Markers: []stats.MarkerReport{}, Unstamped: []CostUnstamped{}}
	ids, completed := completions(events)
	// a card whose critic event is malformed reads as "no record" (F-0688)
	passes, _ := criticPassesByID(events)
	var all []CostFeature
	p := NewPricer()
	reports := map[string]cost.Report{} // each stamped card's report
	for _, id := range ids {
		at := completed[id]
		f, known := byID[id]
		if at.Before(from) || !at.Before(to) || !known {
			continue
		}
		rep.Coverage.Delivered++
		if epic[id] {
			rep.Coverage.Epics++
			continue
		}
		d, ok, err := readCost(repoDir, f, at, p)
		if err != nil {
			return CostsReport{}, err
		}
		if ok {
			d.Critic = criticOf(passes[id])
			all = append(all, d.CostFeature)
			reports[id] = d.Report
		} else {
			rep.Unstamped = append(rep.Unstamped, CostUnstamped{ID: id, Title: f.Title})
		}
	}
	slices.SortFunc(all, func(a, b CostFeature) int {
		if c := a.CompletedAt.Compare(b.CompletedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	rep.Coverage.Stamped, rep.Options = len(all), costOptions(all)
	for _, f := range all {
		rep.Coverage.count(f)
		if q.matches(f) {
			rep.Features = append(rep.Features, f)
		}
	}
	rep.Tools = periodTools(rep.Features, reports)
	rep.summarize(byID)
	process, err := ProcessPerf(repoDir, now)
	if err != nil {
		return CostsReport{}, err
	}
	rep.MinSample, rep.GuardLevel = process.MinSample, process.GuardLevel
	rep.RoleModels, rep.Flow = roleModels(q.Level, rep.Features, reports, reworkOf(events), rep.MinSample), costFlow(rep.Features, reports)
	for _, m := range process.Markers {
		if !m.At.Before(from) && m.At.Before(to) {
			rep.Markers = append(rep.Markers, m)
		}
	}
	return rep, nil
}

// summarize fills what the report says of its matched features.
func (r *CostsReport) summarize(feats map[string]store.Feature) {
	r.Coverage.Matched = len(r.Features)
	r.ModelWeights, r.OldSum, r.RolesOldSum = listSums(r.Features)
	var costs []float64
	for _, f := range r.Features {
		costs = append(costs, f.Weighted)
		for role, v := range f.WeightedByRole {
			r.Roles[role] += v
		}
	}
	r.Mean, r.Median = mean(costs), stats.Median(costs)
	r.CacheRateMedian = medianRate(r.Features)
	r.CriticByLevel, r.CriticByComponent = criticCuts(r.Features, feats)
	r.Weeks = costWeeks(r.Features)
}

// count adds what card f carries of each filter's datum.
func (c *CostCoverage) count(f CostFeature) {
	c.Level += count(f.Level != "")
	c.Model += count(len(f.ByModel) > 0)
	c.Effort += count(f.EffortSource != "unknown")
	c.Vendor += count(len(f.Vendors) > 0)
	c.Roles += count(len(f.ByRole) > 0)
}

// periodTools sums the tools of fs from the anchors already read — no
// transcript, no Compute per card (N-0276) — over the cards that carry a
// measure, and counts those that do not.
func periodTools(fs []CostFeature, reports map[string]cost.Report) CostsTools {
	sum := map[string]cost.ToolStat{}
	out := CostsTools{Top: []CostTool{}}
	for _, f := range fs {
		t := reports[f.ID].Tools
		if t == nil {
			out.NotMeasured++
			continue
		}
		out.Measured++
		for _, tools := range t.ByRole {
			for name, st := range tools {
				sum[name] = sum[name].Add(st)
			}
		}
	}
	for name, st := range sum {
		out.Top = append(out.Top, CostTool{Name: name, Calls: st.Calls, Failed: st.Failed, Bytes: st.Bytes, Images: st.Images})
	}
	slices.SortFunc(out.Top, func(a, b CostTool) int {
		if c := cmp.Compare(b.Calls, a.Calls); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	out.Top = out.Top[:min(len(out.Top), topTools)]
	return out
}

// FeatureCost is the costs detail of feature id: its row, the stamped report
// (`cerne cost <id> --json` read from the stamp), its Gauntlet rounds and the
// providers its document writes recorded.
// store.ErrNotFound for an unknown id; ErrNoCostStamped with no non-zero anchor.
func FeatureCost(repoDir, id string) (CostDetail, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return CostDetail{}, err
	}
	d, err := featureCostIn(repoDir, id, newEventFacts(events))
	if err != nil {
		return CostDetail{}, err
	}
	d.WriteProviders = writeProviders(events, id)
	return d, nil
}

// eventFacts is what FeatureCost folds out of the event log, kept so a batch
// of cards reads and folds the log once (F-0697).
type eventFacts struct {
	completed map[string]time.Time
	passes    map[string][]gauntlet.CriticPass
	rework    map[string]*stats.Rework
}

func newEventFacts(events []domain.Event) eventFacts {
	_, completed := completions(events)
	passes, _ := criticPassesByID(events) // a malformed event of a card reads as no record
	return eventFacts{completed, passes, reworkOf(events)}
}

// featureCostIn is FeatureCost minus the providers, from folded events.
func featureCostIn(repoDir, id string, facts eventFacts) (CostDetail, error) {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return CostDetail{}, err
	}
	d, ok, err := readCost(repoDir, f, facts.completed[id], NewPricer())
	if err != nil {
		return CostDetail{}, err
	}
	if !ok {
		return CostDetail{}, fmt.Errorf("%w for %s: run 'cerne cost %s --stamp' once it is implemented", ErrNoCostStamped, id, id)
	}
	d.Critic, d.CriticPasses = criticOf(facts.passes[id]), append([]gauntlet.CriticPass{}, facts.passes[id]...)
	d.Rework = costReworkOf(facts.rework[id])
	return d, nil
}

// criticCuts is the median of majors per level and per component over the
// cards of fs that have a critic record; a card with two components counts in
// both, and with none in "unknown". Levels in the scale's order, the rest by name.
func criticCuts(fs []CostFeature, feats map[string]store.Feature) (levels, comps []CostCriticCut) {
	byLevel, byComp := map[string][]float64{}, map[string][]float64{}
	for _, f := range fs {
		if f.Critic == nil {
			continue
		}
		m := float64(f.Critic.Majors)
		byLevel[cmpOr(f.Level, "unknown")] = append(byLevel[cmpOr(f.Level, "unknown")], m)
		for _, c := range slices.Compact(slices.Sorted(slices.Values(cmpOrList(feats[f.ID].Components)))) {
			byComp[c] = append(byComp[c], m)
		}
	}
	cut := func(m map[string][]float64, keys []string) []CostCriticCut {
		out := []CostCriticCut{}
		for _, k := range keys {
			if v := m[k]; len(v) > 0 {
				out = append(out, CostCriticCut{Value: k, N: len(v), Majors: sumInts(v), Median: stats.Median(v)})
			}
		}
		return out
	}
	rest := slices.Sorted(maps.Keys(byComp))
	if _, ok := byComp["unknown"]; ok {
		rest = append(slices.DeleteFunc(rest, func(k string) bool { return k == "unknown" }), "unknown")
	}
	scale := []string{"leve", "padrão", "avançado"}
	var other []string // any other level string, then "unknown" last
	for _, k := range slices.Sorted(maps.Keys(byLevel)) {
		if !slices.Contains(scale, k) && k != "unknown" {
			other = append(other, k)
		}
	}
	return cut(byLevel, append(append(scale, other...), "unknown")), cut(byComp, rest)
}

func cmpOrList(l []string) []string {
	if len(l) == 0 {
		return []string{"unknown"}
	}
	return l
}

// criticOf sums a card's passes; nil with none — no record, never zero (F-0688).
func criticOf(ps []gauntlet.CriticPass) *CostCritic {
	if len(ps) == 0 {
		return nil
	}
	c := CostCritic{Passes: len(ps)}
	for _, p := range ps {
		c.Majors += p.Majors
		c.Fixed += len(p.Fixed)
		c.Refuted += len(p.Refuted)
		c.Limits += len(p.Limits)
	}
	return &c
}

// readCost reads feature f's stamped cost — its newest anchor, errata included
// (F-0448) — and what the screen shows beside it: the spec's level, the effort
// (measured, else the result's declared one), the result's Gauntlet record and
// the vendors its models name.
// false with no anchor or an all-zero one (the process panel's no_cost).
func readCost(repoDir string, f store.Feature, at time.Time, p *cost.Pricer) (CostDetail, bool, error) {
	body, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "result.md"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return CostDetail{}, false, fmt.Errorf("costs: read the result of %s: %w", f.ID, err)
	}
	r, ok := cost.StampedReport(repoDir, f.ID)
	if !ok || r.Counters == (cost.Counters{}) {
		return CostDetail{}, false, nil
	}
	spec, err := os.ReadFile(FeatureDocPath(repoDir, f.ID, "spec.md"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return CostDetail{}, false, fmt.Errorf("costs: read the spec of %s: %w", f.ID, err)
	}
	level, _ := doccheck.SpecLevel(spec)
	has, defeats := lint.GauntletRounds(body)
	d := CostDetail{Report: r, RoundList: lint.GauntletRoundList(body)}
	d.CostFeature = CostFeature{ID: f.ID, Title: f.Title, Level: level, State: f.State, CompletedAt: at,
		Tokens: r.Counters, ByRole: r.ByRole, ByModel: r.ByModel, ByEffort: r.ByEffort,
		CacheRate: cacheRate(r.Counters), HasGauntlet: has, Rounds: len(d.RoundList), Defeats: defeats, Efforts: []string{}, ModelEfforts: r.ModelEfforts, EffortSource: "unknown", Time: r.Timing}
	if fr := r.Friction; fr != nil {
		n := fr.Prompts + fr.Interrupts
		d.Interventions = &n
	}
	weighCard(&d, p)
	slices.SortFunc(d.Efforts, func(a, b string) int {
		if c := cmp.Compare(d.WeightedByEffort[b], d.WeightedByEffort[a]); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	if len(d.Efforts) > 0 {
		d.EffortSource = "measured"
	} else if e := restmpl.DeclaredEffort(body); e != "" {
		d.Efforts, d.EffortSource = []string{e}, "declared"
	}
	// The vendor is the cost's: only the models that spent these tokens.
	vendors := map[string]bool{}
	for m := range r.ByModel {
		vendors[modelVendor(m)] = true
	}
	delete(vendors, "")
	d.Vendors = slices.Sorted(maps.Keys(vendors))
	d.CacheRateByModel, d.CacheRateByRole = rates(r.ByModel), rates(r.ByRole)
	d.Combos = RoleCombos(r, p)
	return d, true, nil
}

// weighCard fills every weighted number of a card from its stamp (F-0776).
func weighCard(d *CostDetail, p *cost.Pricer) {
	r, catalog := d.Report, p
	d.WeightedFlat = cost.OldWeighted(r.Counters)
	p.Sum(r.Counters, r.ByModel) // prices every model of the card
	if d.OldTotal = !p.Covers(r.Counters, r.ByModel); d.OldTotal {
		p = p.Flat()
	}
	d.Weighted, d.WeightedByModel = p.Sum(r.Counters, r.ByModel), p.ByModel(r.Counters, r.ByModel)
	d.WeightedByType = p.ByType(r.Counters, r.ByModel)
	var old bool
	if d.WeightedByRole, old = weighParts(p, r.ByRole, r.ByRoleModel); old {
		d.OldSum = append(d.OldSum, oldRoles)
	}
	if d.WeightedByEffort, old = weighParts(p, r.ByEffort, r.ByEffortModel); old {
		d.OldSum = append(d.OldSum, oldEfforts)
	}
	for e := range r.ByEffort {
		if e != "unknown" {
			d.Efforts = append(d.Efforts, e)
		}
	}
	d.WeightedUnattributed = p.Sum(r.Unattributed, r.UnattributedByModel)
	if !p.Covers(r.Unattributed, r.UnattributedByModel) {
		d.WeightedUnattributed = cost.OldWeighted(r.Unattributed)
		d.OldSum = append(d.OldSum, oldUnattributed)
	}
	if len(r.ByRole) > 0 {
		// critic and judge over the sum of the role parts: one unit on both sides.
		var whole float64
		for _, role := range slices.Sorted(maps.Keys(d.WeightedByRole)) {
			whole += d.WeightedByRole[role]
		}
		share := (d.WeightedByRole["critic"] + d.WeightedByRole["judge"]) / whole
		d.GauntletShare = &share
	} else {
		d.WeightedByRole = map[string]float64{"unknown": d.Weighted}
	}
	if len(r.ByEffort) == 0 {
		d.WeightedByEffort["unknown"] = d.Weighted
	}
	d.ModelWeights = catalog.Applied(d.OldTotal)
}

// listSums puts every number of the listed cards in one sum (F-0776): a card
// with tokens no split by model covers puts every total in the flat weights,
// and a role part that is flat puts every role there. It returns the weights
// applied and which of the two happened.
func listSums(fs []CostFeature) (weights []models.ModelWeights, oldTotals, oldRoleSum bool) {
	p := NewPricer()
	for _, f := range fs {
		p.Sum(f.Tokens, f.ByModel)
		oldTotals = oldTotals || !p.Covers(f.Tokens, f.ByModel)
		oldRoleSum = oldRoleSum || slices.Contains(f.OldSum, oldRoles)
	}
	oldRoleSum = oldRoleSum || oldTotals
	for i := range fs {
		if oldTotals {
			flatTotals(&fs[i], p.Flat())
		}
		if oldRoleSum {
			flatRoles(&fs[i])
		}
	}
	return p.Applied(oldTotals), oldTotals, oldRoleSum
}

// flatTotals sums f's total, models and efforts by the flat pricer.
func flatTotals(f *CostFeature, flat *cost.Pricer) {
	f.Weighted, f.WeightedByModel = flat.Sum(f.Tokens, f.ByModel), flat.ByModel(f.Tokens, f.ByModel)
	f.WeightedByEffort = map[string]float64{}
	for e, c := range f.ByEffort {
		f.WeightedByEffort[e] = cost.OldWeighted(c)
	}
	if len(f.ByEffort) == 0 {
		f.WeightedByEffort["unknown"] = f.Weighted
	}
}

// flatRoles sums f's role parts, and the Gauntlet's share of them, by the flat
// weights.
func flatRoles(f *CostFeature) {
	if len(f.ByRole) == 0 {
		f.WeightedByRole = map[string]float64{"unknown": cost.OldWeighted(f.Tokens)}
		return
	}
	f.WeightedByRole = map[string]float64{}
	var whole float64
	for _, role := range slices.Sorted(maps.Keys(f.ByRole)) {
		f.WeightedByRole[role] = cost.OldWeighted(f.ByRole[role])
		whole += f.WeightedByRole[role]
	}
	share := (f.WeightedByRole["critic"] + f.WeightedByRole["judge"]) / whole
	f.GauntletShare = &share
}

// matches reports whether f passes q's filters.
func (q CostsQuery) matches(f CostFeature) bool {
	pick := func(want, have string) bool {
		return want == "" || want == have || want == "unknown" && have == ""
	}
	_, model := f.ByModel[q.Model]
	effort := q.Effort == "" || slices.Contains(f.Efforts, q.Effort) || q.Effort == "unknown" && len(f.Efforts) == 0
	return pick(q.Level, f.Level) && effort &&
		(q.Model == "" || model) && (q.Vendor == "" || slices.Contains(f.Vendors, q.Vendor))
}

// costOptions lists each filter's values among fs, with their counts: levels
// in the scale's order, the rest by name, "unknown" last.
func costOptions(fs []CostFeature) CostOptions {
	levels, models, vendors, efforts := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	for _, f := range fs {
		levels[cmpOr(f.Level, "unknown")]++
		for _, e := range f.Efforts {
			efforts[e]++
		}
		if len(f.Efforts) == 0 {
			efforts["unknown"]++
		}
		for m := range f.ByModel {
			models[m]++
		}
		for _, v := range f.Vendors {
			vendors[v]++
		}
	}
	list := func(n map[string]int, order []string) []CostOption {
		keys := slices.Sorted(maps.Keys(n))
		if order != nil {
			keys = slices.DeleteFunc(slices.Clone(order), func(k string) bool { return n[k] == 0 })
		} else if n["unknown"] > 0 {
			keys = append(slices.DeleteFunc(keys, func(k string) bool { return k == "unknown" }), "unknown")
		}
		out := []CostOption{}
		for _, k := range keys {
			out = append(out, CostOption{Value: k, N: n[k]})
		}
		return out
	}
	return CostOptions{Levels: list(levels, []string{"leve", "padrão", "avançado", "unknown"}), Models: list(models, nil),
		Vendors: list(vendors, nil), Efforts: list(efforts, nil)}
}

// costWeeks groups fs (sorted by completion) by ISO week (UTC).
func costWeeks(fs []CostFeature) []CostWeek {
	out := []CostWeek{}
	var costs [][]float64
	for _, f := range fs {
		t := f.CompletedAt.UTC()
		y, w := t.ISOWeek()
		if key := fmt.Sprintf("%04d-W%02d", y, w); len(out) == 0 || out[len(out)-1].Week != key {
			day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			out = append(out, CostWeek{Week: key, Start: day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))})
			costs = append(costs, nil)
		}
		costs[len(costs)-1] = append(costs[len(costs)-1], f.Weighted)
	}
	for i, c := range costs {
		out[i].Median, out[i].Mean, out[i].N = stats.Median(c), mean(c), len(c)
	}
	return out
}

// completions is each entity's first feature.completed, in the order the
// entities first completed.
func completions(events []domain.Event) ([]string, map[string]time.Time) {
	completed := map[string]time.Time{}
	var ids []string
	for _, ev := range events {
		if ev.Type != "feature.completed" {
			continue
		}
		if t, ok := completed[ev.EntityID]; !ok {
			ids = append(ids, ev.EntityID)
			completed[ev.EntityID] = ev.At
		} else if ev.At.Before(t) {
			completed[ev.EntityID] = ev.At
		}
	}
	return ids, completed
}

// writeProviders is the distinct providers feature id's document writes
// recorded (F-0375), sorted: who drafted, never who spent the cost.
func writeProviders(events []domain.Event, id string) []string {
	seen := map[string]bool{}
	for _, ev := range events {
		if p := strings.TrimSpace(ev.Payload["provider"]); ev.EntityID == id && ev.Type == "feature.doc_edited" && p != "" {
			seen[p] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// modelVendor is the vendor a model id names: claude-* is Anthropic's; any
// other id names none — never guessed.
func modelVendor(model string) string {
	if strings.HasPrefix(model, "claude-") {
		return "anthropic"
	}
	return ""
}

// cacheRate is cache_read over input + cache_creation + cache_read (F-0686);
// output is not input and stays out. nil with nothing in: not measurable, never 0.
func cacheRate(c cost.Counters) *float64 {
	in := c.Input + c.CacheCreation + c.CacheRead
	if in == 0 {
		return nil
	}
	r := float64(c.CacheRead) / float64(in)
	return &r
}

func rates(m map[string]cost.Counters) map[string]*float64 {
	out := make(map[string]*float64, len(m))
	for k, c := range m {
		out[k] = cacheRate(c)
	}
	return out
}

// medianRate is the median of the rates fs have; nil when none has one.
func medianRate(fs []CostFeature) *float64 {
	var v []float64
	for _, f := range fs {
		if f.CacheRate != nil {
			v = append(v, *f.CacheRate)
		}
	}
	if len(v) == 0 {
		return nil
	}
	m := stats.Median(v)
	return &m
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func count(b bool) int {
	if b {
		return 1
	}
	return 0
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func sumInts(v []float64) int {
	n := 0.0
	for _, x := range v {
		n += x
	}
	return int(n)
}
