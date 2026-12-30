package stats

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/models"
)

// EscapeWindow is how long after a delivery a fix linked to it counts as its
// escaped defect (F-0721 reads it beside each card).
const EscapeWindow = window

// The process panel's rule (F-0321): constants, not config, until a real
// project asks to calibrate them.
const (
	MinSample = 8                   // deliveries per side before any verdict
	window    = 28 * 24 * time.Hour // each side of a marker, and the escaped-defect horizon
	resamples = 2000                // bootstrap draws per cost interval
	// Multiplicity (C2): the cost test keeps its 5% per tail (crit. 10). The
	// two guards can now decide a verdict alone (cost inconclusive), so they
	// share a further 2.5% per tail — Bonferroni, 1.25% each, a 97.5% score
	// interval per guard — rather than 5% each, which made a no-change process
	// read piorou 10–12% of the time. Nominal ceiling 7.5% per direction;
	// measured ≈ 4–6% (TestProcessNullCalibration), since the median
	// bootstrap and the score intervals are both conservative.
	guardZ     = 2.241402727604947 // two-sided 97.5% normal quantile
	guardLevel = 0.975
)

// Verdict and guard literals, as the approved spec writes them.
const (
	improved     = "melhorou"
	worsened     = "piorou"
	inconclusive = "inconclusivo"
	guardOK      = "ok"
	guardPending = "pending"
)

// ProcessSample is one delivered feature. Excluded names why it is out of the
// cost sample ("no_cost": no anchor or an all-zero one; "epic": a feature with
// children, whose own anchor is only its orchestration, C12) — it still counts
// as a delivery of its side and week (C13).
type ProcessSample struct {
	ID           string
	CompletedAt  time.Time // first feature.completed
	Excluded     string    // "" (sampled) | "no_cost" | "epic"
	Raw          [4]int64  // input, cache_creation, cache_read, output — the F-0309 anchor
	Unattributed [4]int64  // the anchor's unattributed counters: its sessions' spend outside the binding (C5)
	// Priced and UnattributedPriced are Raw and Unattributed by each model's
	// own weights; nil when the anchor does not split them by model (F-0776).
	Priced, UnattributedPriced *float64
	HasGauntlet                bool        // false: out of the returns guard, never zero returns (crit. 5)
	Returned                   bool        // at least one "Rodada N — derrota"
	Fixes                      []time.Time // created_at of each feature whose fixes names ID (crit. 19)
	Rework                     *Rework     // F-0690: nil = no cycle events (no feature.created), out of the rework series
}

// Rework is one delivery's cycle rework (F-0690): amendments (doc_edited with
// a reason) per document, reverts, and approvals after the first.
type Rework struct {
	Amendments map[string]int // spec | plan | result | other
	Reverts    int
	Renewed    int
	Level      string   // leve | padrão | avançado | "" (the spec's Nível line)
	Facets     []string // the card's facets
}

// Total is every rework event of the delivery.
func (r Rework) Total() int {
	t := r.Reverts + r.Renewed
	for _, n := range r.Amendments {
		t += n
	}
	return t
}

// Marker is a process change: a decision with facet process + component metric.
type Marker struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

// Raw holds one side's median of each raw anchor counter.
type Raw struct {
	Input         float64 `json:"input"`
	CacheCreation float64 `json:"cache_creation"`
	CacheRead     float64 `json:"cache_read"`
	Output        float64 `json:"output"`
}

// Side is one window around a marker: [From, To), cut short at CutBy.
type Side struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	CutBy string    `json:"cut_by,omitempty"`
	// Delivered is every delivery of the window; N the stamped ones sampled.
	// The exclusions are counted per side (C13): a thin or skewed stamped
	// subset shows next to its own numbers.
	Delivered          int     `json:"delivered"`
	ExcludedNoCost     int     `json:"excluded_no_cost"`
	ExcludedEpic       int     `json:"excluded_epic"`
	ExcludedNoGauntlet int     `json:"excluded_no_gauntlet"` // of N: out of the returns guard only
	N                  int     `json:"n"`
	Median             float64 `json:"median"`
	P25                float64 `json:"p25"`
	P75                float64 `json:"p75"`
	RawMedian          Raw     `json:"raw_median"`
	// Coverage (C5): the median weighted spend the bound sessions had outside
	// the binding, and bound / (bound + unattributed) over the side — how
	// much of those sessions the cost above sees. Sessions never bound to a
	// feature are invisible to the panel either way.
	UnattributedMedian float64 `json:"unattributed_median"`
	Coverage           float64 `json:"coverage"`
	// UnattributedOldSum: the side compares by the models' weights but its
	// unattributed tokens have no split by model, so the unattributed median
	// and the coverage are by the flat weights (F-0776).
	UnattributedOldSum bool     `json:"unattributed_old_sum,omitempty"`
	WithGauntlet       int      `json:"with_gauntlet"`
	ReturnedShare      float64  `json:"returned_share"` // of WithGauntlet
	EscapedShare       *float64 `json:"escaped_share"`  // of N; null until the side's last delivery is 28 days old (C10)
}

// MarkerReport is a marker judged before/after.
type MarkerReport struct {
	Marker
	Before  Side   `json:"before"`
	After   Side   `json:"after"`
	Verdict string `json:"verdict"` // melhorou | piorou | inconclusivo
	Code    string `json:"code"`    // small_sample | window_cut | within_noise | cost | quality_guard | quality_worse_cost_flat | quality_better_cost_flat | cost_and_quality_worse
	Reason  string `json:"reason"`
	// OldSum: a delivery of one side has no split by model, so both sides are
	// summed by the flat weights (F-0776).
	OldSum         bool      `json:"old_sum,omitempty"`
	Guarded        bool      `json:"guarded"`            // both guards evaluated: neither pending nor too thin (C9)
	CutSide        string    `json:"cut_side,omitempty"` // window_cut: the side the neighbouring marker cut short
	Cost           string    `json:"cost,omitempty"`     // n >= 8 only
	Returned       string    `json:"returned,omitempty"` // ok | melhorou | piorou | inconclusivo
	Escaped        string    `json:"escaped,omitempty"`  // ok | melhorou | piorou | pending
	CostRatioCI    []float64 `json:"cost_ratio_ci,omitempty"`
	ReturnedDiffCI []float64 `json:"returned_diff_ci,omitempty"`
	EscapedDiffCI  []float64 `json:"escaped_diff_ci,omitempty"`
}

// WeekCost is one ISO week (UTC) of the cost series.
type WeekCost struct {
	Week      string    `json:"week"`  // "2026-W45"
	Start     time.Time `json:"start"` // Monday 00:00 UTC
	Median    float64   `json:"median"`
	N         int       `json:"n"`         // stamped deliveries sampled
	Delivered int       `json:"delivered"` // every delivery of the week (C13)
}

// ReworkWeek is one ISO week of the rework series: the median rework per
// delivery and the share of deliveries with any.
type ReworkWeek struct {
	Week   string    `json:"week"`
	Start  time.Time `json:"start"`
	N      int       `json:"n"`
	Median float64   `json:"median"`
	Share  float64   `json:"share"`
}

// ReworkCut is one level or facet of the rework cuts.
type ReworkCut struct {
	Key    string  `json:"key"`
	N      int     `json:"n"`
	Median float64 `json:"median"`
	Share  float64 `json:"share"`
}

// ReworkTop is one of the deliveries with most rework in the top window.
type ReworkTop struct {
	ID         string         `json:"id"`
	Total      int            `json:"total"`
	Amendments map[string]int `json:"amendments"`
	Reverts    int            `json:"reverts"`
	Renewed    int            `json:"renewed"`
}

// ReworkReport is the rework section of the process panel (F-0690), measured
// apart from cost: a delivery without a cost anchor still counts.
type ReworkReport struct {
	N               int          `json:"n"`                 // deliveries in the series
	ExcludedNoCycle int          `json:"excluded_no_cycle"` // delivered with no feature.created (legacy)
	Weeks           []ReworkWeek `json:"weeks"`
	Levels          []ReworkCut  `json:"levels"`
	Facets          []ReworkCut  `json:"facets"`
	TopWeeks        int          `json:"top_weeks"` // the top 10 covers the last TopWeeks weeks before now
	Top             []ReworkTop  `json:"top"`
}

// ProcessReport is the process panel (F-0321).
type ProcessReport struct {
	// Weights are those of the deliveries' models; OldSum says the weekly
	// series is by the flat weights instead (F-0776).
	Weights            []models.ModelWeights `json:"model_weights"`
	OldSum             bool                  `json:"old_sum,omitempty"`
	Rework             ReworkReport          `json:"rework"`
	Reason             string                `json:"reason,omitempty"` // no sample at all (crit. 16)
	Weeks              []WeekCost            `json:"weeks"`
	Markers            []MarkerReport        `json:"markers"`
	ExcludedNoCost     int                   `json:"excluded_no_cost"`
	ExcludedEpic       int                   `json:"excluded_epic"`
	ExcludedNoGauntlet int                   `json:"excluded_no_gauntlet"` // samples out of the returns guard
	MinSample          int                   `json:"min_sample"`           // deliveries a side needs before any verdict
	GuardLevel         float64               `json:"guard_level"`          // two-sided level of each guard's interval
}

// ComputeProcess builds the process panel from every delivery (excluded ones
// flagged) and the change markers: the weekly median cost, and per marker the
// before/after windows (28 days, cut at the neighbouring marker) with one
// verdict. now decides whether the escaped-defect guard is still pending
// (crit. 20).
func ComputeProcess(samples []ProcessSample, markers []Marker, now time.Time) ProcessReport {
	ss := slices.Clone(samples)
	slices.SortFunc(ss, func(a, b ProcessSample) int {
		if c := a.CompletedAt.Compare(b.CompletedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	ms := slices.Clone(markers)
	slices.SortFunc(ms, func(a, b Marker) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	priced := perModel(sampled(ss))
	r := ProcessReport{Weeks: weeks(ss, priced), OldSum: !priced, Markers: make([]MarkerReport, 0, len(ms)), MinSample: MinSample, GuardLevel: guardLevel}
	r.Rework = computeRework(ss, now)
	all := side(ss, time.Time{}, time.Time{}, "", false, false, now)
	r.ExcludedNoCost, r.ExcludedEpic, r.ExcludedNoGauntlet = all.ExcludedNoCost, all.ExcludedEpic, all.ExcludedNoGauntlet
	if all.N == 0 {
		r.Reason = "no feature with a stamped cost — depends on F-0309 (cerne cost <id> --stamp)"
	}
	for i, m := range ms {
		from, cutBefore := m.At.Add(-window), ""
		if i > 0 && ms[i-1].At.After(from) {
			from, cutBefore = ms[i-1].At, ms[i-1].ID
		}
		to, cutAfter := m.At.Add(window), ""
		if i+1 < len(ms) && ms[i+1].At.Before(to) {
			to, cutAfter = ms[i+1].At, ms[i+1].ID
		}
		before, after := between(ss, from, m.At), between(ss, m.At, to)
		priced := perModel(sampled(before)) && perModel(sampled(after)) // one sum for both sides (F-0776)
		split := priced && unattributedPerModel(sampled(before)) && unattributedPerModel(sampled(after))
		mr := MarkerReport{Marker: m, OldSum: !priced, Before: side(before, from, m.At, cutBefore, priced, split, now), After: side(after, m.At, to, cutAfter, priced, split, now)}
		judge(&mr, sampled(before), sampled(after), now)
		r.Markers = append(r.Markers, mr)
	}
	return r
}

// reworkTopWeeks is the period of the top-10 list (F-0690), as the Gauntlet bar's method.
const reworkTopWeeks = 8

// computeRework builds the rework section from the deliveries sorted by
// completion: epics are out of the panel, a delivery with no cycle events is
// out of the series and counted.
func computeRework(ss []ProcessSample, now time.Time) ReworkReport {
	r := ReworkReport{Weeks: []ReworkWeek{}, Levels: []ReworkCut{}, Facets: []ReworkCut{}, Top: []ReworkTop{},
		TopWeeks: reworkTopWeeks}
	topFrom := now.AddDate(0, 0, -7*reworkTopWeeks)
	var series []ProcessSample
	for _, s := range ss {
		switch {
		case s.Rework == nil && s.Excluded == "epic": // nothing to count: not a legacy delivery
		case s.Rework == nil:
			r.ExcludedNoCycle++
		default:
			series = append(series, s)
		}
	}
	r.N = len(series)
	total := func(s ProcessSample) float64 { return float64(s.Rework.Total()) }
	cut := func(key string, group []ProcessSample) ReworkCut {
		v, any := make([]float64, len(group)), make([]float64, len(group))
		for i, s := range group {
			v[i], any[i] = total(s), bit(total(s) > 0)
		}
		return ReworkCut{Key: key, N: len(group), Median: Median(v), Share: mean(any)}
	}
	var weekKeys []string
	byWeek, byLevel, byFacet := map[string][]ProcessSample{}, map[string][]ProcessSample{}, map[string][]ProcessSample{}
	for _, s := range series { // sorted by time: weeks come in order
		t := s.CompletedAt.UTC()
		y, w := t.ISOWeek()
		key := fmt.Sprintf("%04d-W%02d", y, w)
		if _, ok := byWeek[key]; !ok {
			weekKeys = append(weekKeys, key)
		}
		byWeek[key] = append(byWeek[key], s)
		if t.Before(topFrom) || !t.Before(now) { // the cuts and the top share one window
			continue
		}
		level := s.Rework.Level
		if level == "" {
			level = "none"
		}
		byLevel[level] = append(byLevel[level], s)
		for _, f := range s.Rework.Facets {
			byFacet[f] = append(byFacet[f], s)
		}
		if len(s.Rework.Facets) == 0 {
			byFacet["none"] = append(byFacet["none"], s)
		}
		if total(s) > 0 {
			r.Top = append(r.Top, ReworkTop{ID: s.ID, Total: s.Rework.Total(), Amendments: s.Rework.Amendments, Reverts: s.Rework.Reverts, Renewed: s.Rework.Renewed})
		}
	}
	for _, key := range weekKeys {
		g := byWeek[key]
		t := g[0].CompletedAt.UTC()
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		c := cut(key, g)
		r.Weeks = append(r.Weeks, ReworkWeek{Week: key, Start: day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)), N: c.N, Median: c.Median, Share: c.Share})
	}
	for _, l := range []string{"leve", "padrão", "avançado", "none"} {
		if g := byLevel[l]; len(g) > 0 {
			r.Levels = append(r.Levels, cut(l, g))
		}
	}
	keys := make([]string, 0, len(byFacet))
	for k := range byFacet {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int { // "none" last
		if (a == "none") != (b == "none") {
			return bit2(a == "none") - bit2(b == "none")
		}
		return strings.Compare(a, b)
	})
	for _, k := range keys {
		r.Facets = append(r.Facets, cut(k, byFacet[k]))
	}
	slices.SortFunc(r.Top, func(a, b ReworkTop) int {
		if a.Total != b.Total {
			return b.Total - a.Total
		}
		return strings.Compare(a.ID, b.ID)
	})
	r.Top = r.Top[:min(len(r.Top), 10)]
	return r
}

func bit2(b bool) int {
	if b {
		return 1
	}
	return 0
}

// judge is the one verdict rule (crit. 9-12, 19, 20), in this order: small
// sample; cost interval; returns guard; escaped guard (pending while young);
// any worse guard vetoes; else noise; else the cost verdict.
func judge(m *MarkerReport, before, after []ProcessSample, now time.Time) {
	b, a := m.Before, m.After
	for _, s := range []struct {
		name string
		side Side
	}{{"before", b}, {"after", a}} {
		// A side cut by the neighbouring marker is closed: it can never fill
		// up, so the reason says no verdict is possible instead of asking to
		// wait (C3). Markers are never merged — crit. 7 cuts, it does not join.
		if s.side.N < MinSample && s.side.CutBy != "" {
			m.Verdict, m.Code, m.CutSide = inconclusive, "window_cut", s.name
			m.Reason = fmt.Sprintf("%s window cut at %s: %s → %s UTC (%s, n=%d) — this marker cannot get a verdict",
				s.name, s.side.CutBy, s.side.From.UTC().Format("2006-01-02 15:04"), s.side.To.UTC().Format("2006-01-02 15:04"),
				span(s.side.To.Sub(s.side.From)), s.side.N)
			return
		}
	}
	if b.N < MinSample || a.N < MinSample {
		m.Verdict, m.Code = inconclusive, "small_sample"
		m.Reason = fmt.Sprintf("small sample (n=%d before, n=%d after; %d per side needed)", b.N, a.N, MinSample)
		return
	}
	m.CostRatioCI = bootstrapCI(costs(before, !m.OldSum), costs(after, !m.OldSum), func(b, a []float64) float64 { return Median(a) / Median(b) })
	ratio := a.Median / b.Median
	costText := fmt.Sprintf("median ratio %.2f (90%% CI %.2f–%.2f)", ratio, m.CostRatioCI[0], m.CostRatioCI[1])
	switch {
	case m.CostRatioCI[1] < 1:
		m.Cost = improved
	case m.CostRatioCI[0] > 1:
		m.Cost = worsened
	default:
		m.Cost = inconclusive
	}

	// Each guard reads both ways: its interval wholly above 0 is worse,
	// wholly below 0 is better (C1). notes keeps every guard's line for the
	// reason; worse/better keep the deciding ones.
	var notes, worse, better []string
	guard := func(label string, b, a []float64) (string, []float64) {
		ci := newcombe(b, a, guardZ)
		text := fmt.Sprintf("%s %+.0f pp (%.1f%% CI %+.0f to %+.0f)", label, (mean(a)-mean(b))*100, guardLevel*100, ci[0]*100, ci[1]*100)
		switch {
		case ci[0] > 0:
			worse = append(worse, text)
			return worsened, ci
		case ci[1] < 0:
			better = append(better, text)
			return improved, ci
		}
		notes = append(notes, text)
		return guardOK, ci
	}
	if rb, ra := returns(before), returns(after); len(rb) < MinSample || len(ra) < MinSample {
		m.Returned = inconclusive
		notes = append(notes, fmt.Sprintf("returned guard inconclusive (n=%d before, n=%d after with a Gauntlet)", len(rb), len(ra)))
	} else {
		m.Returned, m.ReturnedDiffCI = guard("returned share", rb, ra)
	}
	if ripe := after[len(after)-1].CompletedAt.Add(window); now.Before(ripe) {
		m.Escaped = guardPending
		notes = append(notes, "escaped defects pending until "+ripe.UTC().Format("2006-01-02"))
	} else {
		m.Escaped, m.EscapedDiffCI = guard("escaped share", escapes(before), escapes(after))
	}

	evaluated := func(g string) bool { return g != inconclusive && g != guardPending }
	m.Guarded = evaluated(m.Returned) && evaluated(m.Escaped)
	dir := "down"
	if ratio > 1 {
		dir = "up"
	}
	costMove := fmt.Sprintf("%s, cost %s %.0f%%", costText, dir, math.Abs(ratio-1)*100)
	switch {
	case len(worse) > 0 && m.Cost == improved: // the guard vetoes the cost gain (crit. 12)
		m.Verdict, m.Code = worsened, "quality_guard"
		m.Reason = "quality guard: " + strings.Join(worse, "; ") + " vetoes " + costText
	case len(worse) > 0 && m.Cost == worsened: // both worse (C20)
		m.Verdict, m.Code = worsened, "cost_and_quality_worse"
		m.Reason = "cost and quality worse: " + costMove + "; " + strings.Join(worse, "; ")
	case len(worse) > 0: // same cost, measurably worse quality (C2)
		m.Verdict, m.Code = worsened, "quality_worse_cost_flat"
		m.Reason = "quality worse, no detectable cost difference: " + strings.Join(worse, "; ") + "; " + costText + joinNotes(better)
	case m.Cost != inconclusive:
		m.Verdict, m.Code = m.Cost, "cost"
		m.Reason = costMove + joinNotes(append(better, notes...))
	case len(better) > 0: // same cost, measurably better quality (C1)
		m.Verdict, m.Code = improved, "quality_better_cost_flat"
		m.Reason = "quality better, no detectable cost difference: " + strings.Join(better, "; ") + "; " + costText + joinNotes(notes)
	default:
		// crit. 10's literal reason, then (C15) which range the interval
		// cannot tell apart, with the sample sizes: low power, not "no effect".
		m.Verdict, m.Code = inconclusive, "within_noise"
		m.Reason = fmt.Sprintf("difference within noise: %s — changes in that range are not distinguishable with n=%d before, n=%d after",
			costText, b.N, a.N) + joinNotes(notes)
	}
}

// span renders a window's length: "2h8m" under two days, else whole days.
func span(d time.Duration) string {
	if d >= 48*time.Hour {
		return fmt.Sprintf("%.0f days", d.Hours()/24)
	}
	return strings.TrimSuffix(d.Round(time.Minute).String(), "0s")
}

func joinNotes(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return "; " + strings.Join(notes, "; ")
}

// bootstrapCI is the 90% percentile interval of stat over resamples of both
// sides, each with replacement, from a fresh fixed-seed generator: the same
// input always gives the same interval, whatever else the report holds.
// ponytail: percentile bootstrap, 2000 draws per CI; BCa if a real project shows skewed intervals.
func bootstrapCI(before, after []float64, stat func(b, a []float64) float64) []float64 {
	rng := rand.New(rand.NewPCG(0x0321, 0x2026))
	b, a := make([]float64, len(before)), make([]float64, len(after))
	vals := make([]float64, resamples)
	for i := range vals {
		for j := range b {
			b[j] = before[rng.IntN(len(before))]
		}
		for j := range a {
			a[j] = after[rng.IntN(len(after))]
		}
		vals[i] = stat(b, a)
	}
	slices.Sort(vals)
	return []float64{vals[resamples*5/100-1], vals[resamples*95/100-1]}
}

// newcombe is the hybrid score interval of mean(after) − mean(before) for 0/1
// values (Newcombe 1998, method 10): Wilson intervals per side, combined. Unlike
// a percentile bootstrap it keeps its width when a side is all zero — the
// usual case for returns and escapes.
func newcombe(before, after []float64, z float64) []float64 {
	pb, pa := mean(before), mean(after)
	lb, ub := wilson(pb, len(before), z)
	la, ua := wilson(pa, len(after), z)
	d := pa - pb
	return []float64{d - math.Hypot(pa-la, ub-pb), d + math.Hypot(ua-pa, pb-lb)}
}

// wilson is the Wilson score interval of a proportion p observed over n.
func wilson(p float64, n int, z float64) (lo, hi float64) {
	nn, z2 := float64(n), z*z
	center := (p + z2/(2*nn)) / (1 + z2/nn)
	half := z / (1 + z2/nn) * math.Sqrt(p*(1-p)/nn+z2/(4*nn*nn))
	return center - half, center + half
}

// side summarizes one window's deliveries: counts over all, statistics over
// the sampled ones.
func side(all []ProcessSample, from, to time.Time, cutBy string, priced, split bool, now time.Time) Side {
	ss := sampled(all)
	s := Side{From: from, To: to, CutBy: cutBy, Delivered: len(all), N: len(ss)}
	for _, x := range all {
		switch x.Excluded {
		case "no_cost":
			s.ExcludedNoCost++
		case "epic":
			s.ExcludedEpic++
		}
	}
	if len(ss) == 0 {
		return s
	}
	c := costs(ss, priced)
	s.Median, s.P25, s.P75 = Median(c), quantile(c, 0.25), quantile(c, 0.75)
	var raw [4][]float64
	for _, x := range ss {
		for k := range raw {
			raw[k] = append(raw[k], float64(x.Raw[k]))
		}
	}
	s.RawMedian = Raw{Median(raw[0]), Median(raw[1]), Median(raw[2]), Median(raw[3])}
	s.coverage(ss, priced, split)
	r := returns(ss)
	s.WithGauntlet, s.ReturnedShare, s.ExcludedNoGauntlet = len(r), mean(r), len(ss)-len(r)
	// A delivery under 28 days old has not had time to reveal its defect: the
	// side's share would read low exactly where crit. 20 says not to look.
	if !now.Before(ss[len(ss)-1].CompletedAt.Add(window)) {
		e := mean(escapes(ss))
		s.EscapedShare = &e
	}
	return s
}

// weeks is the cost series: one entry per ISO week holding a sampled delivery,
// with every delivery of that week counted alongside.
func weeks(ss []ProcessSample, priced bool) []WeekCost {
	var all []WeekCost
	var byWeek [][]float64
	for _, s := range ss { // sorted by time: one week's deliveries are contiguous
		t := s.CompletedAt.UTC()
		y, w := t.ISOWeek()
		key := fmt.Sprintf("%04d-W%02d", y, w)
		if len(all) == 0 || all[len(all)-1].Week != key {
			day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			all = append(all, WeekCost{Week: key, Start: day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))})
			byWeek = append(byWeek, nil)
		}
		all[len(all)-1].Delivered++
		if s.Excluded == "" {
			byWeek[len(byWeek)-1] = append(byWeek[len(byWeek)-1], s.cost(priced))
		}
	}
	out := []WeekCost{}
	for i, c := range byWeek {
		if len(c) > 0 {
			all[i].Median, all[i].N = Median(c), len(c)
			out = append(out, all[i])
		}
	}
	return out
}

// sampled keeps the deliveries in the cost sample.
func sampled(ss []ProcessSample) []ProcessSample {
	var out []ProcessSample
	for _, s := range ss {
		if s.Excluded == "" {
			out = append(out, s)
		}
	}
	return out
}

// between keeps the deliveries completed in [from, to).
func between(ss []ProcessSample, from, to time.Time) []ProcessSample {
	var out []ProcessSample
	for _, s := range ss {
		if !s.CompletedAt.Before(from) && s.CompletedAt.Before(to) {
			out = append(out, s)
		}
	}
	return out
}

// oldSum is a counter set ([input, cache_creation, cache_read, output]) by the
// flat weights.
func oldSum(r [4]int64) float64 {
	return models.OldWeights().Sum(r[0], r[1], 0, r[2], r[3])
}

// perModel reports whether every delivery of ss has its sum by the models'
// weights: only then does a set use it, so no set mixes the two sums.
func perModel(ss []ProcessSample) bool {
	return !slices.ContainsFunc(ss, func(s ProcessSample) bool { return s.Priced == nil })
}

// cost is the delivery's weighted tokens, by the models' weights when priced.
func (s ProcessSample) cost(priced bool) float64 {
	if priced {
		return *s.Priced
	}
	return oldSum(s.Raw)
}

func costs(ss []ProcessSample, priced bool) []float64 {
	out := make([]float64, len(ss))
	for i, s := range ss {
		out[i] = s.cost(priced)
	}
	return out
}

// unattributedPerModel reports whether every delivery of ss has its
// unattributed tokens summed by the models' weights.
func unattributedPerModel(ss []ProcessSample) bool {
	return !slices.ContainsFunc(ss, func(s ProcessSample) bool { return s.UnattributedPriced == nil })
}

// coverage fills the side's unattributed median and coverage. Bound and
// unattributed are divided, so both use one sum (F-0776).
func (s *Side) coverage(ss []ProcessSample, priced, split bool) {
	s.UnattributedOldSum = priced && !split
	un := make([]float64, len(ss))
	for i, x := range ss {
		if split {
			un[i] = *x.UnattributedPriced
		} else {
			un[i] = oldSum(x.Unattributed)
		}
	}
	bound := sum(costs(ss, split))
	s.UnattributedMedian, s.Coverage = Median(un), bound/(bound+sum(un))
}

// returns is 1/0 per delivery with a Gauntlet record (crit. 4-5).
func returns(ss []ProcessSample) []float64 {
	var out []float64
	for _, s := range ss {
		if s.HasGauntlet {
			out = append(out, bit(s.Returned))
		}
	}
	return out
}

// escapes is 1/0 per delivery: a fix created in (completion, completion+28d]
// (crit. 19) — one created before completion is in-cycle rework.
func escapes(ss []ProcessSample) []float64 {
	out := make([]float64, len(ss))
	for i, s := range ss {
		for _, t := range s.Fixes {
			if t.After(s.CompletedAt) && !t.After(s.CompletedAt.Add(window)) {
				out[i] = 1
				break
			}
		}
	}
	return out
}

func bit(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func sum(v []float64) float64 {
	var t float64
	for _, x := range v {
		t += x
	}
	return t
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var sum float64
	for _, x := range v {
		sum += x
	}
	return sum / float64(len(v))
}

// Median is the middle value, or the mean of the two middle ones (the rule of
// medianAndP90).
func Median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// quantile is the nearest-rank p-quantile: the ceil(p·n)-th smallest value.
func quantile(v []float64, p float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	i := int(math.Ceil(p*float64(len(s)))) - 1
	return s[max(0, min(i, len(s)-1))]
}

// Tokens renders a weighted token count compactly: 4.4M, 12.3k, 950.
func Tokens(v float64) string {
	switch {
	case v >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	}
	return fmt.Sprintf("%.0f", v)
}
