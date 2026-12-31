package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// DashboardIndicator is one indicator of the period beside the one before
// (F-0708). N is the items behind the value. Null is "cannot be known", never 0.
type DashboardIndicator struct {
	Value     *float64 `json:"value"`
	Previous  *float64 `json:"previous"`
	N         int      `json:"n"`
	PreviousN *int     `json:"previous_n"`
}

// DashboardColumn is one stacked column: the week or day it starts on (UTC).
type DashboardColumn struct {
	Start string             `json:"start"`
	Total float64            `json:"total"`
	Parts map[string]float64 `json:"parts"`
}

// DashboardChange is a process change with the panel's verdict (F-0321) and
// the median cost per card on each side; null with no card sampled there.
type DashboardChange struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	At      time.Time `json:"at"`
	Verdict string    `json:"verdict"`
	Guarded bool      `json:"guarded"` // both quality guards were measured
	Code    string    `json:"code"`
	Before  *float64  `json:"before"`
	After   *float64  `json:"after"`
	// OldSum: the two medians are by the flat weights (F-0776).
	OldSum bool `json:"old_sum,omitempty"`
}

// DashboardModel is one model's weighted spend in the period.
type DashboardModel struct {
	Model    string  `json:"model"`
	Weighted float64 `json:"weighted"`
}

// DashboardItem is one card or work with its weighted cost.
type DashboardItem struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Weighted float64 `json:"weighted"`
}

// DashboardCards is what a project with the feature flow on charts.
type DashboardCards struct {
	Delivered []DashboardColumn `json:"delivered"` // by type: feature, bug, epic, task
	Spend     []DashboardColumn `json:"spend"`     // by role: builder, main, review, other
	// SpendOldSum: the columns by role are by the flat weights (F-0776).
	SpendOldSum bool `json:"spend_old_sum,omitempty"`
	// OldSum: a delivery with no split by model puts the totals, the weekly
	// medians or a change it enters in the flat weights.
	OldSum bool `json:"old_sum,omitempty"`
	// Unpriced: a model of these cards has no weights in the catalog (F-0776).
	Unpriced bool `json:"unpriced,omitempty"`
	// CostWeeks is the whole history, whatever the period; ReworkWeeks the
	// chart's weeks.
	CostWeeks   []stats.WeekCost   `json:"cost_weeks"`
	ReworkWeeks []stats.ReworkWeek `json:"rework_weeks"`
	Changes     []DashboardChange  `json:"changes"`
	Models      []DashboardModel   `json:"models"`
	TopCards    []DashboardItem    `json:"top_cards"`
}

// DashboardBase is what a project with no feature flow charts instead: the
// knowledge base and the agents' use of it. A block with too little data to
// show is an empty list, or null for Searches.
type DashboardBase struct {
	LiveTotal   int               `json:"live_total"`
	Created     []DashboardColumn `json:"created"`      // by kind
	ClosedWorks []DashboardColumn `json:"closed_works"` // part "work"
	Themes      []DashboardTheme  `json:"themes"`
	Kinds       []DashboardKind   `json:"kinds"` // the live items
	// Searches is what the period's searches led to, from 8 searches on.
	Searches  *SearchOutcomes   `json:"searches"`
	Notes     []NoteCount       `json:"notes"`
	UseSince  *time.Time        `json:"use_since"`
	WorkSpend []DashboardColumn `json:"work_spend"` // from two measured works on, with TopWorks and Changes
	// OldSumWorks counts the charted works whose cost is by the flat weights (F-0776).
	Unpriced    bool               `json:"unpriced,omitempty"` // a model of these works has no weights (F-0776)
	OldSumWorks int                `json:"old_sum_works,omitempty"`
	TopWorks    []DashboardItem    `json:"top_works"`
	Changes     []stats.Marker     `json:"changes"`
	Agents      []DashboardAgent   `json:"agents"`
	Skills      []DashboardSkill   `json:"skills"`
	Runbooks    []DashboardRunbook `json:"runbooks"`
	Gaps        []Gap              `json:"gaps"`
	Attention   DashboardAttention `json:"attention"`
}

// DashboardTheme is one component's live items and those made in the period.
type DashboardTheme struct {
	Component string `json:"component"`
	N         int    `json:"n"`
	New       int    `json:"new"`
}

// DashboardKind is the live items of one kind.
type DashboardKind struct {
	Kind string `json:"kind"`
	N    int    `json:"n"`
}

// DashboardAgent is one agent's tool calls in the period.
type DashboardAgent struct {
	Agent  string `json:"agent"`
	Calls  int    `json:"calls"`
	Failed int    `json:"failed"`
}

// DashboardSkill is one skill's calls in the period.
type DashboardSkill struct {
	Name  string `json:"name"`
	Calls int    `json:"calls"`
}

// DashboardRunbook is one runbook's runs in the period, and those that
// departed from it.
type DashboardRunbook struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Runs     int    `json:"runs"`
	Deviated int    `json:"deviated"`
}

// DashboardAttention is what asks for a person in a knowledge base; the
// blocking lint is GET /api/lint's.
type DashboardAttention struct {
	UnreviewedNotes int      `json:"unreviewed_notes"`
	StalledRuns     []string `json:"stalled_runs"` // work ids
	Unanswered      int      `json:"unanswered"`
	RarelyQueried   bool     `json:"rarely_queried"`
}

// DashboardReport is GET /api/dashboard (F-0708): the last Days UTC days
// beside the Days before them.
type DashboardReport struct {
	Days          int    `json:"days"`
	Since         string `json:"since"`
	Until         string `json:"until"`
	PreviousSince string `json:"previous_since"`
	PreviousUntil string `json:"previous_until"`
	MinSample     int    `json:"min_sample"`
	// Bucket is "week", or "day" for a project with under three weeks of data.
	Bucket     string                        `json:"bucket"`
	Indicators map[string]DashboardIndicator `json:"indicators"`
	// Cards with the feature flow on, Base with it off; the other is null.
	Cards *DashboardCards `json:"cards"`
	Base  *DashboardBase  `json:"base"`
	// Dream is what the accepted dreaming proposals did, null with none
	// accepted in the period (F-0731).
	Dream *DreamResult `json:"dream"`
	// NotesHistory is null with under two weeks of notes (F-0737).
	NotesHistory *NotesHistory `json:"notes_history"`
}

const (
	dashTopCards  = 5
	dashMinWeeks  = 8
	dashYoungDays = 21 // under this much data the columns are days
)

// Dashboard builds the summary from the backend clone at repoDir for the
// project at projDir, reading the events and the features once; a project with
// no feature flow also reads this machine's logs beside the clone. Read-only:
// the anchors and the results, never a transcript.
func Dashboard(repoDir, projDir string, now time.Time, days int) (DashboardReport, error) {
	now = now.UTC()
	today := utcDay(now)
	since, end := today.AddDate(0, 0, 1-days), today.AddDate(0, 0, 1)
	prevSince := since.AddDate(0, 0, -days)
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return DashboardReport{}, err
	}
	feats, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return DashboardReport{}, err
	}
	var first time.Time
	for _, ev := range events {
		if first.IsZero() || ev.At.Before(first) {
			first = ev.At
		}
	}
	rep := DashboardReport{Days: days, Since: since.Format(time.DateOnly), Until: today.Format(time.DateOnly),
		PreviousSince: prevSince.Format(time.DateOnly), PreviousUntil: since.AddDate(0, 0, -1).Format(time.DateOnly),
		Indicators: map[string]DashboardIndicator{}}
	p := dashPeriod{since: since, end: end, prevSince: prevSince,
		// With no event before this period there is no previous one: unknown, not zero.
		known: !first.IsZero() && first.Before(since)}
	rep.Bucket, p.cols = dashColumns(first, now, days)

	gauntlet := true
	if cfg, _, err := project.LoadConfig(projDir); err == nil {
		gauntlet = cfg.Gates.GauntletEnabled()
	}
	rep.MinSample = stats.ComputeProcess(nil, nil, now).MinSample
	rep.Dream = DreamResultOf(events, since, end)
	var notes []store.Note
	flow := project.FeaturesEnabled(projDir)
	if flow {
		err = dashCards(&rep, p, repoDir, events, feats, now, gauntlet)
	} else {
		notes, err = dashBase(&rep, p, repoDir, events, now)
	}
	if err != nil {
		return DashboardReport{}, err
	}
	// Fail open: a note or a queue that does not read leaves the history out,
	// and the rest of the panel answers.
	if flow {
		notes, err = store.LoadAllNotes(repoDir)
	}
	if err == nil {
		if h, err := notesHistory(repoDir, events, notes, today, days); err == nil && h != nil {
			h.rankNotes(events, notes, since, end)
			rep.NotesHistory = h
		}
	}
	return rep, nil
}

// dashPeriod is the period [since, end), the one before it from prevSince, and
// the chart's columns.
type dashPeriod struct {
	since, end, prevSince time.Time
	known                 bool // the previous period has data
	cols                  dashCols
}

// side says where at falls: 1 the period, -1 the one before, 0 neither.
func (p dashPeriod) side(at time.Time) int {
	switch {
	case !at.Before(p.since) && at.Before(p.end):
		return 1
	case !at.Before(p.prevSince) && at.Before(p.since):
		return -1
	}
	return 0
}

// shows reports whether the dashboard charts or compares what happened at at.
func (p dashPeriod) shows(at time.Time) bool { return p.side(at) != 0 || !at.Before(p.cols.first) }

// dashSample holds one indicator's items on each side.
type dashSample struct{ cur, prev []float64 }

func (s *dashSample) add(side int, v float64) {
	switch side {
	case 1:
		s.cur = append(s.cur, v)
	case -1:
		s.prev = append(s.prev, v)
	}
}

// indicator reads both sides with value, which answers nil for "unknown".
func (s dashSample) indicator(known bool, value func([]float64) *float64) DashboardIndicator {
	out := DashboardIndicator{Value: value(s.cur), N: len(s.cur)}
	if known {
		n := len(s.prev)
		out.Previous, out.PreviousN = value(s.prev), &n
	}
	return out
}

func floatp(v float64) *float64 { return &v }

func countValue(v []float64) *float64 { return floatp(float64(len(v))) }

// valueOf is f over the items, unknown with none.
func valueOf(f func([]float64) float64) func([]float64) *float64 {
	return func(v []float64) *float64 {
		if len(v) == 0 {
			return nil
		}
		return floatp(f(v))
	}
}

func sum(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

// dashCols is the columns' first day and length, in days each.
type dashCols struct {
	first   time.Time
	step, n int
}

// dashColumns is the weeks of this period and the one before, at least eight,
// ending on the running one, by the Monday rule of #/costs; a project with
// under three weeks of data gets its days instead.
func dashColumns(first, now time.Time, days int) (string, dashCols) {
	today := utcDay(now)
	if !first.IsZero() && now.Sub(first) < dashYoungDays*24*time.Hour {
		from := utcDay(first)
		return "day", dashCols{from, 1, max(1, int(today.Sub(from).Hours()/24)+1)}
	}
	return "week", dashWeeks(today, days)
}

// dashWeeks is the weekly columns of a period of days, whatever the project's age.
func dashWeeks(today time.Time, days int) dashCols {
	n := max(dashMinWeeks, (2*days+6)/7)
	return dashCols{monday(today).AddDate(0, 0, -7*(n-1)), 7, n}
}

// empty is one zero column per bucket.
func (c dashCols) empty() []DashboardColumn {
	out := make([]DashboardColumn, c.n)
	for i := range out {
		out[i] = DashboardColumn{Start: c.first.AddDate(0, 0, i*c.step).Format(time.DateOnly), Parts: map[string]float64{}}
	}
	return out
}

// add puts v on part of the column at falls in, if the chart reaches it.
func (c dashCols) add(cols []DashboardColumn, at time.Time, part string, v float64) {
	if d := at.Sub(c.first); d >= 0 {
		if i := int(d.Hours()/24) / c.step; i < len(cols) {
			cols[i].Total += v
			cols[i].Parts[part] += v
		}
	}
}

func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// monday is 00:00 UTC of t's ISO week, where #/costs starts a week.
func monday(t time.Time) time.Time {
	day := utcDay(t)
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}

// deliveryType names a delivery by its id's prefix.
func deliveryType(id string) string {
	switch prefix, _, _ := strings.Cut(id, "-"); prefix {
	case "B":
		return "bug"
	case "E":
		return "epic"
	case "T":
		return "task"
	}
	return "feature"
}

// roleGroup is the dashboard's four roles; no record of the role is "other".
func roleGroup(role string) string {
	switch role {
	case "builder", "main":
		return role
	case "critic", "judge":
		return "review"
	}
	return "other"
}

// dashCards fills the indicators and charts of the feature flow. Deliveries and
// costs follow #/costs (an entity with no record is out, an epic costs nothing
// of its own); rework, medians and verdicts are the process panel's.
func dashCards(rep *DashboardReport, p dashPeriod, repoDir string, events []domain.Event, feats []store.Feature, now time.Time, gauntlet bool) error {
	byID, epic := map[string]store.Feature{}, map[string]bool{}
	for _, f := range feats {
		byID[f.ID] = f
		if f.Parent != "" {
			epic[f.Parent] = true
		}
	}
	created := map[string]time.Time{}
	for _, ev := range events {
		if t, ok := created[ev.EntityID]; ev.Type == "feature.created" && (!ok || ev.At.Before(t)) {
			created[ev.EntityID] = ev.At
		}
	}
	bodies := map[string][]byte{}
	pricer := NewPricer()
	samples, markers, err := samplesFrom(repoDir, events, feats, bodies, pricer)
	if err != nil {
		return err
	}
	panel := stats.ComputeProcess(samples, markers, now)

	out := &DashboardCards{Delivered: p.cols.empty(), Spend: p.cols.empty(), CostWeeks: panel.Weeks,
		ReworkWeeks: []stats.ReworkWeek{}, Changes: []DashboardChange{}, Models: []DashboardModel{}, TopCards: []DashboardItem{}}
	rep.Cards = out
	var deliveries, lead, defeats dashSample
	var costed []dashSpent
	ids, completed := completions(events)
	for _, id := range ids {
		at := completed[id]
		f, known := byID[id]
		side := p.side(at)
		if !known || side == 0 && at.Before(p.cols.first) {
			continue
		}
		deliveries.add(side, 1)
		p.cols.add(out.Delivered, at, deliveryType(id), 1)
		if c, ok := created[id]; ok {
			lead.add(side, at.Sub(c).Seconds())
		}
		if epic[id] {
			continue
		}
		r, ok := cost.StampedReportFrom(repoDir, id, bodies[id])
		if !ok || r.Counters == (cost.Counters{}) {
			continue
		}
		costed = append(costed, dashSpent{id: id, title: f.Title, at: at, side: side, report: r})
	}
	spend := dashCardSpend(out, p, costed, panel.OldSum)
	for _, s := range samples {
		if _, known := byID[s.ID]; known && s.HasGauntlet {
			v := 0.0
			if s.Returned {
				v = 1
			}
			defeats.add(p.side(s.CompletedAt), v)
		}
	}
	rep.Indicators["deliveries"] = deliveries.indicator(p.known, countValue)
	rep.Indicators["spend"] = spend.indicator(p.known, valueOf(sum))
	rep.Indicators["cost_median"] = spend.indicator(p.known, valueOf(stats.Median))
	rep.Indicators["lead_median_seconds"] = lead.indicator(p.known, valueOf(stats.Median))
	if gauntlet {
		rep.Indicators["defeat_share"] = defeats.indicator(p.known, valueOf(mean))
	}
	for _, w := range panel.Rework.Weeks {
		if !w.Start.Before(monday(p.cols.first)) {
			out.ReworkWeeks = append(out.ReworkWeeks, w)
		}
	}
	for _, m := range panel.Markers {
		c := DashboardChange{ID: m.ID, Title: m.Title, At: m.At, Verdict: m.Verdict, Guarded: m.Guarded, Code: m.Code, OldSum: m.OldSum}
		if m.Before.N > 0 {
			c.Before = floatp(m.Before.Median)
		}
		if m.After.N > 0 {
			c.After = floatp(m.After.Median)
		}
		out.Changes = append(out.Changes, c)
	}
	return nil
}

// dashSpent is one delivery's cost.
type dashSpent struct {
	id, title string
	at        time.Time
	side      int
	report    cost.Report
}

// dashCardSpend fills the cards' spend: the columns by role, the models and the
// costliest cards. One delivery of either period, or of the weekly medians beside
// them (panelOld), with tokens no split by model covers puts all of it in the flat
// weights (F-0776).
func dashCardSpend(out *DashboardCards, p dashPeriod, cards []dashSpent, panelOld bool) (spend dashSample) {
	pricer, old := NewPricer(), panelOld
	for _, c := range cards {
		pricer.Sum(c.report.Counters, c.report.ByModel)
		old = old || !pricer.Covers(c.report.Counters, c.report.ByModel)
	}
	out.Unpriced, out.OldSum = len(pricer.Unpriced()) > 0, old
	pricer = sumBy(pricer, old)
	byModel := map[string]float64{}
	for _, c := range cards {
		weighted := pricer.Sum(c.report.Counters, c.report.ByModel)
		spend.add(c.side, weighted)
		if c.side != 1 {
			continue
		}
		for m, v := range pricer.ByModel(c.report.Counters, c.report.ByModel) {
			byModel[m] += v
		}
		out.TopCards = append(out.TopCards, DashboardItem{ID: c.id, Title: c.title, Weighted: weighted})
	}
	for m, v := range byModel {
		out.Models = append(out.Models, DashboardModel{m, v})
	}
	slices.SortFunc(out.Models, func(a, b DashboardModel) int {
		return cmp.Or(cmp.Compare(b.Weighted, a.Weighted), strings.Compare(a.Model, b.Model))
	})
	out.TopCards = costliestItems(out.TopCards)
	out.SpendOldSum = addRoleSpend(pricer, p.cols, out.Spend, cards)
	return spend
}

// addRoleSpend fills the columns by role. A card with a role no split by model
// covers, or a flat pricer, puts every card's columns in the flat weights.
func addRoleSpend(p *cost.Pricer, cols dashCols, out []DashboardColumn, cards []dashSpent) (old bool) {
	old = p.IsFlat()
	for _, c := range cards {
		for role, v := range c.report.ByRole {
			old = old || !p.Covers(v, c.report.ByRoleModel[role])
		}
	}
	p = sumBy(p, old)
	for _, c := range cards {
		byRole := map[string]float64{}
		for role, v := range c.report.ByRole {
			byRole[role] = p.Sum(v, c.report.ByRoleModel[role])
		}
		if len(byRole) == 0 {
			byRole["unknown"] = p.Sum(c.report.Counters, c.report.ByModel)
		}
		for _, role := range slices.Sorted(maps.Keys(byRole)) { // one order, so two reads sum the same
			cols.add(out, c.at, roleGroup(role), byRole[role])
		}
	}
	return old
}

// costliestItems keeps the five that cost most.
func costliestItems(items []DashboardItem) []DashboardItem {
	slices.SortFunc(items, func(a, b DashboardItem) int {
		return cmp.Or(cmp.Compare(b.Weighted, a.Weighted), strings.Compare(a.ID, b.ID))
	})
	return items[:min(len(items), dashTopCards)]
}
