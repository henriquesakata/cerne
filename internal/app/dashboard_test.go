package app

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dashNow is a Wednesday. With 7 days the period is 04-30..05-06 and the one
// before it 04-23..04-29.
var dashNow = time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC)

func dashAt(month time.Month, day, hour int) time.Time {
	return time.Date(2026, month, day, hour, 0, 0, 0, time.UTC)
}

func dashEvent(t *testing.T, repoDir, id, typ string, at time.Time) {
	t.Helper()
	ev := domain.NewEvent(id, typ, nil, "test")
	ev.At = at
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}
}

// dashCard delivers id at done, asked for lead before; input > 0 stamps a cost
// split between the roles of byRole (nil: no split); gauntlet is the body of
// the result's section.
func dashCard(t *testing.T, repoDir, id string, done time.Time, lead time.Duration, input int64, byRole map[string]int64, gauntlet string) {
	t.Helper()
	body := "# " + id + "\n\n## Resultado\n\nEntregue.\n"
	if gauntlet != "" {
		body += "\n## Gauntlet\n\n" + gauntlet + "\n"
	}
	if input > 0 {
		r := cost.Report{ID: id, Counters: cost.Counters{Input: input}, Messages: 1, Sessions: 1,
			ByModel: map[string]cost.Counters{"model-a": {Input: input}}}
		if byRole != nil {
			r.ByRole = map[string]cost.Counters{}
			for role, v := range byRole {
				r.ByRole[role] = cost.Counters{Input: v}
			}
		}
		var err error
		if body, err = cost.Stamp(body, r); err != nil {
			t.Fatalf("Stamp: %v", err)
		}
	}
	seedDelivered(t, repoDir, id, done, body)
	dashEvent(t, repoDir, id, "feature.created", done.Add(-lead))
}

const (
	dashLost = "Rodada 1 — derrota: \"a\"\nRodada 2 — vitória: \"b\""
	dashWon  = "Rodada 1 — vitória: \"a\""
)

func seedDashboard(t *testing.T) string {
	t.Helper()
	repoDir := newPanelBackend(t)
	// An old delivery, so the project is months old and weeks are charted.
	dashCard(t, repoDir, "F-0001", dashAt(3, 2, 12), time.Hour, 100, nil, "")
	// Previous period: the last second of it, and one costing 300.
	dashCard(t, repoDir, "F-0002", time.Date(2026, 4, 29, 23, 59, 59, 0, time.UTC), 4*time.Hour, 300, map[string]int64{"builder": 300}, dashWon)
	// Redelivered: the first delivery, in the previous period, is the one that counts.
	dashCard(t, repoDir, "B-0001", dashAt(4, 24, 12), 2*time.Hour, 500, nil, "")
	dashEvent(t, repoDir, "B-0001", "feature.completed", dashAt(5, 1, 12))
	// Current period: its first instant, one without cost, and an epic.
	dashCard(t, repoDir, "F-0003", dashAt(4, 30, 0), time.Hour, 1000, map[string]int64{"builder": 400, "main": 300, "critic": 100, "judge": 100, "other": 100}, dashLost)
	dashCard(t, repoDir, "T-0001", dashAt(5, 4, 12), 3*time.Hour, 0, nil, dashWon)
	dashCard(t, repoDir, "F-0004", dashAt(5, 5, 12), 5*time.Hour, 200, nil, "")
	dashCard(t, repoDir, "E-0001", dashAt(5, 5, 13), 48*time.Hour, 5000, nil, "")
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0009", Title: "child", Parent: "E-0001", State: domain.StateCandidate}); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	return repoDir
}

// dashProject is a project dir with one setting.
func dashProject(t *testing.T, key, value string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), nil, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := project.SetSetting(dir, key, project.ScopeProject, value); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	return dir
}

func dashboard(t *testing.T, repoDir string, days int) DashboardReport {
	t.Helper()
	rep, err := Dashboard(repoDir, t.TempDir(), dashNow, days)
	if err != nil {
		t.Fatalf("Dashboard: %v", err)
	}
	return rep
}

func indicator(t *testing.T, rep DashboardReport, key, value, previous string, n int, previousN string) {
	t.Helper()
	i, ok := rep.Indicators[key]
	if !ok {
		t.Fatalf("no indicator %q in %v", key, rep.Indicators)
	}
	show := func(p *float64) string {
		if p == nil {
			return "null"
		}
		return fmt.Sprint(math.Round(*p*100) / 100)
	}
	pn := "null"
	if i.PreviousN != nil {
		pn = fmt.Sprint(*i.PreviousN)
	}
	if show(i.Value) != value || show(i.Previous) != previous || i.N != n || pn != previousN {
		t.Errorf("%s = %s/%s n=%d/%s, want %s/%s n=%d/%s", key, show(i.Value), show(i.Previous), i.N, pn, value, previous, n, previousN)
	}
}

// F-0708 crit. 2, 3, 4, 18
func TestDashboardIndicatorsOfThisPeriodAndTheOneBefore(t *testing.T) {
	rep := dashboard(t, seedDashboard(t), 7)
	got := []string{rep.Since, rep.Until, rep.PreviousSince, rep.PreviousUntil}
	if want := []string{"2026-04-30", "2026-05-06", "2026-04-23", "2026-04-29"}; !reflect.DeepEqual(got, want) {
		t.Errorf("periods = %v, want %v", got, want)
	}
	if rep.MinSample != 8 {
		t.Errorf("min_sample = %d", rep.MinSample)
	}
	// F-0003, T-0001, F-0004, E-0001 against F-0002, B-0001.
	indicator(t, rep, "deliveries", "4", "2", 4, "2")
	// The epic's own cost stays out, as on #/costs: F-0003 + F-0004.
	indicator(t, rep, "spend", "1200", "800", 2, "2")
	indicator(t, rep, "cost_median", "600", "400", 2, "2")
	// Lead of 1h, 3h, 5h, 48h: 4h. Before: 4h and 2h.
	indicator(t, rep, "lead_median_seconds", "14400", "10800", 4, "2")
	// With a Gauntlet record: F-0003 lost, T-0001 (no cost) did not.
	indicator(t, rep, "defeat_share", "0.5", "0", 2, "1")
}

// F-0708 crit. 6, 7
func TestDashboardWeeklyColumns(t *testing.T) {
	rep := dashboard(t, seedDashboard(t), 7)
	if rep.Bucket != "week" || rep.Cards == nil {
		t.Fatalf("bucket = %q, cards = %v", rep.Bucket, rep.Cards)
	}
	d, s := rep.Cards.Delivered, rep.Cards.Spend
	if len(d) != 8 || len(s) != 8 || d[0].Start != "2026-03-16" || d[7].Start != "2026-05-04" {
		t.Fatalf("columns = %d/%d, first %+v", len(d), len(s), d)
	}
	// The week of 04-27 holds F-0002 (previous) and F-0003 (current).
	want := DashboardColumn{Start: "2026-04-27", Total: 2, Parts: map[string]float64{"feature": 2}}
	if !reflect.DeepEqual(d[6], want) {
		t.Errorf("week of 04-27 = %+v", d[6])
	}
	want = DashboardColumn{Start: "2026-05-04", Total: 3, Parts: map[string]float64{"task": 1, "feature": 1, "epic": 1}}
	if !reflect.DeepEqual(d[7], want) {
		t.Errorf("running week = %+v", d[7])
	}
	want = DashboardColumn{Start: "2026-04-27", Total: 1300, Parts: map[string]float64{"builder": 700, "main": 300, "review": 200, "other": 100}}
	if !reflect.DeepEqual(s[6], want) {
		t.Errorf("spend of 04-27 = %+v", s[6])
	}
	// No role recorded: all of it is "other".
	want = DashboardColumn{Start: "2026-05-04", Total: 200, Parts: map[string]float64{"other": 200}}
	if !reflect.DeepEqual(s[7], want) {
		t.Errorf("spend of the running week = %+v", s[7])
	}
}

// F-0708 crit. 2, 6
func TestDashboardWeeksStartOnMondayAsCosts(t *testing.T) {
	repoDir := newPanelBackend(t)
	dashCard(t, repoDir, "F-0001", dashAt(3, 2, 12), time.Hour, 100, nil, "")
	dashCard(t, repoDir, "F-0002", time.Date(2026, 4, 26, 23, 59, 59, 0, time.UTC), time.Hour, 1, nil, "") // Sunday
	dashCard(t, repoDir, "F-0003", dashAt(4, 27, 0), time.Hour, 2, nil, "")                                // Monday
	rep := dashboard(t, repoDir, 28)
	starts := map[string]float64{}
	for _, c := range rep.Cards.Spend {
		starts[c.Start] = c.Total
	}
	if len(rep.Cards.Spend) != 8 || starts["2026-04-20"] != 1 || starts["2026-04-27"] != 2 {
		t.Errorf("spend = %v", starts)
	}
	for _, w := range costWeeks([]CostFeature{{CompletedAt: dashAt(4, 27, 0)}}) {
		if _, ok := starts[w.Start.Format(time.DateOnly)]; !ok {
			t.Errorf("costs starts the week on %s, no such column", w.Start)
		}
	}
	// 90 days: this period and the one before are 180 days, 26 weeks.
	if n := len(dashboard(t, repoDir, 90).Cards.Delivered); n != 26 {
		t.Errorf("90 days = %d columns", n)
	}
}

// F-0708 crit. 8, 9
func TestDashboardEvolutionModelsAndCostliestCards(t *testing.T) {
	repoDir := seedDashboard(t)
	d := store.Decision{ID: "D-0001", Title: "New builder model", State: domain.DecisionActive,
		Facets: []string{"process"}, Components: []string{"metric"}, CreatedAt: dashAt(4, 1, 0)}
	if err := store.SaveDecision(repoDir, d); err != nil {
		t.Fatalf("SaveDecision: %v", err)
	}
	rep := dashboard(t, repoDir, 7)
	// The whole history, whatever the period.
	w := rep.Cards.CostWeeks
	if len(w) != 4 || w[0].Week != "2026-W10" || w[0].Median != 100 {
		t.Errorf("cost weeks = %+v", w)
	}
	// Rework: the chart's weeks only, by the F-0690 rule.
	rw := rep.Cards.ReworkWeeks
	if len(rw) != 3 || rw[0].Start.Format(time.DateOnly) != "2026-04-20" || rw[0].Share != 0 {
		t.Errorf("rework weeks = %+v", rw)
	}
	panel, err := ProcessPerf(repoDir, dashNow)
	if err != nil {
		t.Fatal(err)
	}
	m := panel.Markers[0]
	c := rep.Cards.Changes
	if len(c) != 1 || c[0].ID != "D-0001" || c[0].Title != "New builder model" || !c[0].At.Equal(m.At) ||
		c[0].Verdict != m.Verdict || c[0].Guarded != m.Guarded || c[0].Code != m.Code || c[0].Before != nil || *c[0].After != m.After.Median {
		t.Errorf("changes = %+v, panel = %+v", c, m)
	}
	if want := []DashboardModel{{Model: "model-a", Weighted: 1200}}; !reflect.DeepEqual(rep.Cards.Models, want) {
		t.Errorf("models = %+v", rep.Cards.Models)
	}
	want := []DashboardItem{{ID: "F-0003", Title: "Feature F-0003", Weighted: 1000}, {ID: "F-0004", Title: "Feature F-0004", Weighted: 200}}
	if !reflect.DeepEqual(rep.Cards.TopCards, want) {
		t.Errorf("top cards = %+v", rep.Cards.TopCards)
	}
	for i := range 6 {
		dashCard(t, repoDir, fmt.Sprintf("F-01%02d", i), dashAt(5, 5, 12), time.Hour, int64(i+1), nil, "")
	}
	if n := len(dashboard(t, repoDir, 7).Cards.TopCards); n != 5 {
		t.Errorf("top cards = %d, want 5", n)
	}
}

// F-0708 crit. 4
func TestDashboardWithNothingToCompareWith(t *testing.T) {
	repoDir := newPanelBackend(t)
	dashCard(t, repoDir, "F-0001", dashAt(5, 4, 12), time.Hour, 100, nil, "")
	rep := dashboard(t, repoDir, 7)
	indicator(t, rep, "deliveries", "1", "null", 1, "null")
	indicator(t, rep, "spend", "100", "null", 1, "null")
	indicator(t, rep, "cost_median", "100", "null", 1, "null")
	indicator(t, rep, "defeat_share", "null", "null", 0, "null")

	// A log older than a period with no delivery: zero is a fact there.
	dashEvent(t, repoDir, "F-0001", "feature.doc_edited", dashAt(3, 2, 12))
	rep = dashboard(t, repoDir, 7)
	indicator(t, rep, "deliveries", "1", "0", 1, "0")
	indicator(t, rep, "cost_median", "100", "null", 1, "0")
}

// F-0708 crit. 2
func TestDashboardChartsDaysOfAYoungProject(t *testing.T) {
	repoDir := newPanelBackend(t)
	dashCard(t, repoDir, "F-0001", dashAt(5, 4, 12), 48*time.Hour, 100, nil, "")
	rep := dashboard(t, repoDir, 28)
	d := rep.Cards.Delivered
	if rep.Bucket != "day" || len(d) != 5 || d[0].Start != "2026-05-02" || d[4].Start != "2026-05-06" || d[2].Total != 1 || rep.Cards.Spend[2].Total != 100 {
		t.Errorf("bucket %q, columns %+v", rep.Bucket, d)
	}
}

// F-0708 crit. 18
func TestDashboardListsAreNeverNull(t *testing.T) {
	rep := dashboard(t, newPanelBackend(t), 28)
	raw, err := json.Marshal(rep.Cards)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) == "null" || strings.Contains(string(raw), "null") {
		t.Errorf("cards of an empty project = %s", raw)
	}
}

// F-0708 crit. 17
func TestDashboardWithoutTheGauntletHasNoDefeatShare(t *testing.T) {
	repoDir, projDir := seedDashboard(t), dashProject(t, "gates.gauntlet", "off")
	rep, err := Dashboard(repoDir, projDir, dashNow, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rep.Indicators["defeat_share"]; ok || len(rep.Indicators) != 4 {
		t.Errorf("indicators = %v", rep.Indicators)
	}
}

// F-0708 crit. 7: an anchor backfilled in the errata is the card's cost, as on
// #/costs (F-0448).
func TestDashboardSpendTakesTheErrataAnchor(t *testing.T) {
	repoDir := seedDashboard(t)
	backfill, err := cost.Stamp("", cost.Report{ID: "F-0004", Counters: cost.Counters{Input: 900}, Messages: 1, Sessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AppendErrata(repoDir, "F-0004", backfill, "test", dashNow); err != nil {
		t.Fatal(err)
	}
	indicator(t, dashboard(t, repoDir, 7), "spend", "1900", "800", 2, "2")
}
