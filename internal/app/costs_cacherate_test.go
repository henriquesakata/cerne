package app

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestCacheRate (F-0686 crit. 1, 4): cache_read over everything that went in;
// output stays out; nothing in is nil, never zero.
func TestCacheRate(t *testing.T) { // F-0686 crit. 1, 4
	f := func(v float64) *float64 { return &v }
	for name, tc := range map[string]struct {
		in   cost.Counters
		want *float64
	}{
		"common":     {cost.Counters{Input: 10, CacheCreation: 20, CacheRead: 70, Output: 5}, f(0.7)},
		"read only":  {cost.Counters{CacheRead: 9}, f(1)},
		"input only": {cost.Counters{Input: 9}, f(0)},
		"huge out":   {cost.Counters{Input: 50, CacheRead: 50, Output: 1 << 40}, f(0.5)},
		"all zero":   {cost.Counters{}, nil},
		"output":     {cost.Counters{Output: 3}, nil},
	} {
		got := cacheRate(tc.in)
		if (got == nil) != (tc.want == nil) || got != nil && math.Abs(*got-*tc.want) > 1e-9 {
			t.Errorf("%s: cacheRate = %v, want %v", name, got, tc.want)
		}
	}
}

// TestCostsCacheRate (F-0686 crit. 2, 3, 5): the list carries each card's rate
// and the median of the cards that have one; the detail carries it by model
// and by role.
func TestCostsCacheRate(t *testing.T) { // F-0686 crit. 2, 3, 5
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seed := func(id string, r cost.Report) {
		f := store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: day}); err != nil {
			t.Fatal(err)
		}
		r.ID, r.Messages, r.Sessions = id, 1, 1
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
	seed("F-0001", cost.Report{Counters: cost.Counters{Input: 10, CacheRead: 90},
		ByModel: map[string]cost.Counters{"claude-opus-5-5": {Input: 10, CacheRead: 30}, "claude-haiku-5": {CacheRead: 60}},
		ByRole:  map[string]cost.Counters{"main": {Input: 10, CacheRead: 90}, "critic": {Output: 4}}})
	seed("F-0002", cost.Report{Counters: cost.Counters{Input: 50, CacheRead: 50}})
	seed("F-0003", cost.Report{Counters: cost.Counters{Output: 7}})
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*float64{}
	for _, f := range rep.Features {
		got[f.ID] = f.CacheRate
	}
	if got["F-0001"] == nil || math.Abs(*got["F-0001"]-0.9) > 1e-9 || got["F-0002"] == nil || *got["F-0002"] != 0.5 || got["F-0003"] != nil {
		t.Fatalf("rates = %v %v %v, want 0.9, 0.5, nil", got["F-0001"], got["F-0002"], got["F-0003"])
	}
	if rep.CacheRateMedian == nil || math.Abs(*rep.CacheRateMedian-0.7) > 1e-9 {
		t.Fatalf("median = %v, want 0.7 over the two cards with a rate", rep.CacheRateMedian)
	}
	d, err := FeatureCost(repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if r := d.CacheRateByModel["claude-opus-5-5"]; r == nil || math.Abs(*r-0.75) > 1e-9 || *d.CacheRateByModel["claude-haiku-5"] != 1 {
		t.Fatalf("by model = %v", d.CacheRateByModel)
	}
	if r, ok := d.CacheRateByRole["critic"]; !ok || r != nil || *d.CacheRateByRole["main"] != 0.9 {
		t.Fatalf("by role = %v, want main 0.9 and critic null", d.CacheRateByRole)
	}
	rep, err = Costs(repo, CostsQuery{Since: day, Until: day, Model: "none"}, day)
	if err != nil || rep.CacheRateMedian != nil {
		t.Fatalf("no cards: median = %v err %v, want nil", rep.CacheRateMedian, err)
	}
}
