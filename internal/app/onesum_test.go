package app

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/models"
	"github.com/henriquesakata/cerne/internal/store"
)

const sumSonnet = "claude-sonnet-5-5"

// oneCard is a stamp of 1000 Sonnet output tokens: 2500 by the model's
// weights, 5000 by the flat ones.
func oneCard(id string, split bool) cost.Report {
	c := cost.Counters{Output: 1000}
	r := cost.Report{ID: id, Counters: c, Messages: 1, Sessions: 1}
	if split {
		r.ByModel = map[string]cost.Counters{sumSonnet: c}
	}
	return r
}

// F-0776 crit. 6: the list's role sums never add a card with no roles in the
// new sum to the flat roles of another.
func TestCostsRolesHoldOneSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo, day := t.TempDir(), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	withRoles := oneCard("F-0001", true)
	withRoles.ByRole = map[string]cost.Counters{"main": withRoles.Counters}
	seedPriced(t, repo, "F-0001", day, withRoles)
	seedPriced(t, repo, "F-0002", day, oneCard("F-0002", true))
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]float64{"main": 5000, "unknown": 5000}; !maps.Equal(rep.Roles, want) || !rep.RolesOldSum || rep.Mean != 2500 || rep.OldSum {
		t.Errorf("roles %v (old %v), mean %v, old totals %v", rep.Roles, rep.RolesOldSum, rep.Mean, rep.OldSum)
	}
}

// F-0776 crit. 6: one card with no split by model puts the list's totals,
// mean, median, weeks and models in the flat sum, and says so.
func TestCostsTotalsHoldOneSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo, day := t.TempDir(), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seedPriced(t, repo, "F-0001", day, oneCard("F-0001", false))
	seedPriced(t, repo, "F-0002", day, oneCard("F-0002", true))
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OldSum || rep.Mean != 5000 || rep.Median != 5000 || rep.Weeks[0].Median != 5000 || rep.Features[1].Weighted != 5000 ||
		rep.Features[1].WeightedByModel[sumSonnet] != 5000 || rep.Features[1].WeightedByEffort["unknown"] != 5000 ||
		rep.Roles["unknown"] != 10000 || len(rep.ModelWeights) != 0 {
		t.Errorf("old %v mean %v feature %+v roles %v weights %v", rep.OldSum, rep.Mean, rep.Features[1], rep.Roles, rep.ModelWeights)
	}
}

func seedCostWork(t *testing.T, repo, id, model string, split bool, at time.Time) {
	t.Helper()
	// stored is what an older close left: the flat sum
	c := &store.WorkCost{Output: 1000, Weighted: 5000, ByModel: map[string]float64{model: 5000}, MeasuredAt: at}
	if split {
		c.TokensByModel = map[string]store.TokenCounters{model: {Output: 1000}}
	}
	if err := store.SaveWork(repo, store.Work{ID: id, Title: id, State: domain.WorkDone, CreatedAt: at, UpdatedAt: at, Cost: c}); err != nil {
		t.Fatal(err)
	}
}

// F-0776 crit. 6: works with and without a split by model are never added in
// two sums; the report says it is the old one.
func TestWorkCostsHoldOneSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo, day := t.TempDir(), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seedCostWork(t, repo, "W-0001", sumSonnet, false, day)
	seedCostWork(t, repo, "W-0002", sumSonnet, true, day)
	rep, err := WorkCosts(repo, day.Truncate(24*time.Hour), day.Truncate(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	old := slices.DeleteFunc(slices.Clone(rep.Works), func(r WorkCostRow) bool { return !r.OldSum })
	if rep.Weighted != 10000 || rep.OldSum != 1 || len(old) != 2 {
		t.Errorf("weighted %v, without a split %d, rows in the old sum %d of %+v", rep.Weighted, rep.OldSum, len(old), rep.Works)
	}
}

// F-0776 crit. 6: the dashboard's work spend compares two periods by one sum.
func TestDashboardWorkSpendHoldsOneSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := newPanelBackend(t)
	dashEvent(t, repo, "N-0001", "note.created", dashAt(3, 2, 12)) // the period before is known
	seedCostWork(t, repo, "W-0001", sumSonnet, false, dashAt(4, 24, 12))
	seedCostWork(t, repo, "W-0002", sumSonnet, true, dashAt(5, 1, 12))
	seedCostWork(t, repo, "W-0003", sumSonnet, true, dashAt(5, 4, 12))
	rep := baseDashboard(t, repo)
	i := rep.Indicators["work_spend"]
	if i.Value == nil || i.Previous == nil || *i.Value != 10000 || *i.Previous != 5000 || rep.Base.OldSumWorks != 1 {
		t.Errorf("work spend %+v, old works %d", i, rep.Base.OldSumWorks)
	}
}

// F-0776 crit. 6: the dashboard's card spend compares two periods by one sum.
func TestDashboardSpendHoldsOneSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := newPanelBackend(t)
	seedPriced(t, repo, "F-0001", dashAt(4, 24, 12), oneCard("F-0001", false))
	seedPriced(t, repo, "F-0002", dashAt(5, 4, 12), oneCard("F-0002", true))
	rep := dashboard(t, repo, 7)
	i := rep.Indicators["spend"]
	if i.Value == nil || i.Previous == nil || *i.Value != 5000 || *i.Previous != 5000 || !rep.Cards.SpendOldSum ||
		rep.Cards.TopCards[0].Weighted != 5000 || rep.Cards.Models[0].Weighted != 5000 {
		t.Errorf("spend %+v, old %v, top %+v, models %+v", i, rep.Cards.SpendOldSum, rep.Cards.TopCards, rep.Cards.Models)
	}
}

// F-0776 crit. 3: a model with no weights is named where a work's cost and
// the dashboard are shown.
func TestModelWithNoWeightsIsNamed(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := newPanelBackend(t)
	seedCostWork(t, repo, "W-0001", "model-a", true, dashAt(5, 1, 12))
	seedCostWork(t, repo, "W-0002", sumSonnet, true, dashAt(5, 4, 12))
	seedPriced(t, repo, "F-0001", dashAt(5, 4, 12), cost.Report{ID: "F-0001", Counters: cost.Counters{Output: 1}, Messages: 1, Sessions: 1,
		ByModel: map[string]cost.Counters{"model-a": {Output: 1}}})
	rep, err := WorkCosts(repo, dashAt(5, 1, 0), dashAt(5, 4, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rep.ModelWeights, func(w models.ModelWeights) bool { return w.Model == "model-a" && w.Old }) || len(rep.ModelWeights) != 2 {
		t.Errorf("weights %+v", rep.ModelWeights)
	}
	if d, b := dashboard(t, repo, 7), baseDashboard(t, repo); !d.Cards.Unpriced || !b.Base.Unpriced {
		t.Errorf("dashboard: works %v, cards %v", b.Base.Unpriced, d.Cards.Unpriced)
	}
	line := workCostLine(store.WorkCost{Output: 1, TokensByModel: map[string]store.TokenCounters{"model-a": {Output: 1}}})
	if !strings.Contains(line, "flat weights for model-a: no weights in the model catalog") {
		t.Errorf("line: %q", line)
	}
	line = workCostLine(store.WorkCost{Output: 2, TokensByModel: map[string]store.TokenCounters{sumSonnet: {Output: 1}}})
	if !strings.Contains(line, "flat weights: some tokens have no model named for them") {
		t.Errorf("partly split line: %q", line)
	}
}

// baseDashboard is the dashboard of repo with the feature flow off.
func baseDashboard(t *testing.T, repo string) DashboardReport {
	t.Helper()
	rep, err := Dashboard(repo, dashProject(t, "features.enabled", "false"), dashNow, 7)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// F-0776 crit. 6: a card partly split is flat in its total and every part, and
// flagged; every listed card also carries its flat total.
func TestCardWithAPartialSplitIsFlat(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo, day := t.TempDir(), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	r := oneCard("F-0001", true)
	r.ByModel = map[string]cost.Counters{sumSonnet: {Output: 400}}
	r.ByRole = map[string]cost.Counters{"critic": {Output: 400}, "main": {Output: 600}}
	r.ByRoleModel = map[string]map[string]cost.Counters{"critic": r.ByModel, "main": {sumSonnet: {Output: 600}}}
	seedPriced(t, repo, "F-0001", day, r)
	seedPriced(t, repo, "F-0002", day, oneCard("F-0002", true))
	d, err := FeatureCost(repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if !d.OldTotal || d.Weighted != 5000 || d.WeightedFlat != 5000 || d.WeightedByRole["critic"] != 2000 || *d.GauntletShare != 0.4 {
		t.Errorf("detail %+v", d.CostFeature)
	}
	n, err := FeatureCost(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	if n.OldTotal || n.Weighted != 2500 || n.WeightedFlat != 5000 {
		t.Errorf("priced detail %+v", n.CostFeature)
	}
}

// F-0776 crit. 6: an unsplit delivery outside the dashboard's periods puts its
// weekly medians in the old sum, and the dashboard says so.
func TestDashboardMarksThePanelsOldSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := newPanelBackend(t)
	seedPriced(t, repo, "F-0001", dashAt(1, 5, 12), oneCard("F-0001", false))
	seedPriced(t, repo, "F-0002", dashAt(5, 4, 12), oneCard("F-0002", true))
	rep := dashboard(t, repo, 7)
	if v := rep.Indicators["spend"].Value; !rep.Cards.OldSum || v == nil || *v != 5000 || rep.Cards.TopCards[0].Weighted != 5000 {
		t.Errorf("cards %+v, spend %+v", rep.Cards, rep.Indicators["spend"])
	}
}

// F-0776 crit. 3: the dream report names an API model with no weights.
func TestDreamReportNamesAModelWithNoWeights(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := newPanelBackend(t)
	events := []domain.Event{dreamEv(dreamT0, "dream", "dream.ingested", map[string]string{"mode": "byo-key", "model": "model-a", "input_tokens": "100", "output_tokens": "10"})}
	got, err := DreamPasses(repo, events, dreamT0.Add(-time.Hour), dreamT0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Unpriced, []string{"model-a"}) {
		t.Errorf("unpriced = %v", got.Unpriced)
	}
}
