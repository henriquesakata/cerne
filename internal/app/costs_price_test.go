package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func seedPriced(t *testing.T, repo, id string, day time.Time, r cost.Report) {
	t.Helper()
	if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}); err != nil {
		t.Fatal(err)
	}
	if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: day}); err != nil {
		t.Fatal(err)
	}
	body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", r)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0776 crit. 5, 6, 7: a card's total is summed by its models' weights; the
// parts its stamp does not split by model keep the flat ones and are marked;
// the list carries the weights and never adds the two sums in one role.
func TestCostsMarkTheOldSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo, day := t.TempDir(), time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	const sonnet = "claude-sonnet-5-5"
	c := cost.Counters{Input: 1000}
	by := map[string]cost.Counters{sonnet: c}
	old := cost.Report{Counters: c, ByModel: by, ByRole: map[string]cost.Counters{"critic": c}, Unattributed: c, Messages: 1, Sessions: 1}
	newer := old
	newer.ByRoleModel = map[string]map[string]cost.Counters{"critic": by}
	newer.UnattributedByModel = by
	old.ID, newer.ID = "F-0001", "F-0002"
	seedPriced(t, repo, "F-0001", day, old)
	seedPriced(t, repo, "F-0002", day, newer)

	d, err := FeatureCost(repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if d.Weighted != 500 || d.WeightedByRole["critic"] != 1000 || d.WeightedUnattributed != 1000 || *d.GauntletShare != 1 ||
		!slices.Equal(d.OldSum, []string{"roles", "unattributed"}) || d.WeightedByType["input"] != 500 || len(d.ModelWeights) != 1 {
		t.Fatalf("old card = %+v, by type %v", d.CostFeature, d.WeightedByType)
	}
	d, err = FeatureCost(repo, "F-0002")
	if err != nil {
		t.Fatal(err)
	}
	if d.Weighted != 500 || d.WeightedByRole["critic"] != 500 || d.WeightedUnattributed != 500 || *d.GauntletShare != 1 || len(d.OldSum) != 0 {
		t.Fatalf("new card = %+v", d.CostFeature)
	}
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.RolesOldSum || rep.Roles["critic"] != 2000 || rep.Mean != 500 || len(rep.ModelWeights) != 1 || rep.ModelWeights[0].Model != sonnet || rep.ModelWeights[0].Input != 0.5 {
		t.Fatalf("list: old %v roles %v mean %v weights %+v", rep.RolesOldSum, rep.Roles, rep.Mean, rep.ModelWeights)
	}
}

// F-0776 crit. 5, 6: a work with its split by model is summed again; one
// recorded before has only the weighted number, kept and marked.
func TestWorkCostsMarkTheOldSum(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	p := NewPricer()
	split := &store.WorkCost{Input: 1000, Weighted: 1, TokensByModel: map[string]store.TokenCounters{"claude-sonnet-5-5": {Input: 1000}}}
	if got, by, old := workWeighted(p, split); got != 500 || by["claude-sonnet-5-5"] != 500 || old {
		t.Errorf("split: %v %v %v", got, by, old)
	}
	stored := &store.WorkCost{Input: 1000, Weighted: 1000, ByModel: map[string]float64{"m": 1000}}
	if got, _, old := workWeighted(p, stored); got != 1000 || !old {
		t.Errorf("stored: %v %v", got, old)
	}
}
