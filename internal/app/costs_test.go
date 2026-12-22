package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0391 crit. 7: a vendor comes only from the models that spent the cost.
func TestCostVendors(t *testing.T) {
	for in, want := range map[string]string{"claude-opus-5-5": "anthropic", "gpt-5": "", "<synthetic>": ""} {
		if got := modelVendor(in); got != want {
			t.Errorf("modelVendor(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCostsCarryTime (F-0528 crit. 12, 14): the costs row and the detail carry
// the active time of the stamped anchor; a stamp from before the time existed
// carries none (nil, never zero).
func TestCostsCarryTime(t *testing.T) { // F-0528 crit. 12, 14
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seed := func(id string, tm *cost.Timing) {
		f := store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: day}); err != nil {
			t.Fatal(err)
		}
		r := cost.Report{ID: id, Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{"claude-opus-5-5": {Input: 5}}, Timing: tm}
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
	seed("F-0001", &cost.Timing{ActiveSeconds: 600, WallSeconds: 600, ByPhase: map[string]int64{"plano": 600}, ByActivity: map[string]int64{"pesquisa": 600}})
	seed("F-0002", nil)
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*cost.Timing{}
	for _, f := range rep.Features {
		got[f.ID] = f.Time
	}
	if got["F-0001"] == nil || got["F-0001"].ActiveSeconds != 600 || got["F-0001"].ByPhase["plano"] != 600 {
		t.Fatalf("F-0001 time = %+v, want the stamped 600 s", got["F-0001"])
	}
	if tm, ok := got["F-0002"]; !ok || tm != nil {
		t.Fatalf("F-0002 time = %+v (present %v), want nil", tm, ok)
	}
	d, err := FeatureCost(repo, "F-0001")
	if err != nil || d.Report.Timing == nil || d.Report.ByActivity["pesquisa"] != 600 {
		t.Fatalf("detail report timing = %+v err %v, want by_activity pesquisa 600", d.Report.Timing, err)
	}
}

// TestCostsSumTheTools (F-0685 crit. 4, 5, 6): the detail carries each role's
// tools and the subagents by type from the stamped anchor; the list sums the
// 10 most called tools over the filtered cards, counts the cards with no
// measure apart, and a card stamped before the measure has none (nil, not zero).
func TestCostsSumTheTools(t *testing.T) { // F-0685 crit. 4, 5, 6
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seed := func(id string, tl *cost.ToolUse) {
		f := store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: day}); err != nil {
			t.Fatal(err)
		}
		r := cost.Report{ID: id, Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{"claude-opus-5-5": {Input: 5}}, Tools: tl}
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
	many := map[string]cost.ToolStat{}
	for i := 0; i < 12; i++ {
		many[string(rune('a'+i))] = cost.ToolStat{Calls: 1}
	}
	seed("F-0001", &cost.ToolUse{ByRole: map[string]map[string]cost.ToolStat{
		"main":    {"Bash": {Calls: 5, Failed: 1, Bytes: 100}, "Read": {Calls: 2, Bytes: 10}},
		"builder": {"Bash": {Calls: 3, Bytes: 50, Images: 1}},
	}, Subagents: map[string]cost.SubagentStat{"dev": {Count: 1, Calls: 3}}})
	seed("F-0002", &cost.ToolUse{ByRole: map[string]map[string]cost.ToolStat{"main": many}})
	seed("F-0003", nil)
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Tools.Measured != 2 || rep.Tools.NotMeasured != 1 || len(rep.Tools.Top) != 10 {
		t.Fatalf("tools = %+v, want 2 measured, 1 not, 10 listed", rep.Tools)
	}
	if want := (CostTool{Name: "Bash", Calls: 8, Failed: 1, Bytes: 150, Images: 1}); rep.Tools.Top[0] != want {
		t.Fatalf("top[0] = %+v, want %+v", rep.Tools.Top[0], want)
	}
	d, err := FeatureCost(repo, "F-0001")
	if err != nil || d.Report.Tools == nil || d.Report.Tools.ByRole["builder"]["Bash"].Calls != 3 ||
		!reflect.DeepEqual(d.Report.Tools.Subagents, map[string]cost.SubagentStat{"dev": {Count: 1, Calls: 3}}) {
		t.Fatalf("detail tools = %+v err %v", d.Report.Tools, err)
	}
	if d, err := FeatureCost(repo, "F-0003"); err != nil || d.Report.Tools != nil {
		t.Fatalf("old anchor: tools = %+v err %v, want nil", d.Report.Tools, err)
	}
}

// TestCostsListInterventions (F-0687 crit. 5, 6): a card's Intervenções column
// is its typed messages plus its interruptions from the stamped anchor; a card
// stamped before the measure has none (nil, never zero); the detail carries
// the whole block.
func TestCostsListInterventions(t *testing.T) { // F-0687 crit. 5, 6
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seed := func(id string, fr *cost.Friction) {
		f := store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: day}); err != nil {
			t.Fatal(err)
		}
		r := cost.Report{ID: id, Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{"claude-opus-5-5": {Input: 5}}, Friction: fr}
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
	seed("F-0001", &cost.Friction{Prompts: 3, Interrupts: 2, Compactions: 1, Reads: 4, DistinctFiles: 3, Rereads: 1, TopRereads: []cost.PathCount{{Path: "a.go", Count: 1}}})
	seed("F-0002", &cost.Friction{})
	seed("F-0003", nil)
	rep, err := Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*int{}
	for _, f := range rep.Features {
		got[f.ID] = f.Interventions
	}
	if got["F-0001"] == nil || *got["F-0001"] != 5 {
		t.Fatalf("F-0001 interventions = %v, want 5", got["F-0001"])
	}
	if got["F-0002"] == nil || *got["F-0002"] != 0 {
		t.Fatalf("F-0002 interventions = %v, want a measured 0", got["F-0002"])
	}
	if v, ok := got["F-0003"]; !ok || v != nil {
		t.Fatalf("F-0003 interventions = %v (present %v), want nil", v, ok)
	}
	d, err := FeatureCost(repo, "F-0001")
	if err != nil || d.Report.Friction == nil || d.Report.Friction.Compactions != 1 || d.Report.Friction.TopRereads[0].Path != "a.go" {
		t.Fatalf("detail friction = %+v err %v", d.Report.Friction, err)
	}
}

// F-0689 crit. 4, 5: the card's cost page (FeatureCost, the server's detail)
// reads the cerne friction from the anchor, as `cost --json` does for a
// stamped card; it has no unstamped card to read the logs for. An anchor
// without it is not measured.
func TestFeatureCostCarriesTheCerneFriction(t *testing.T) { // F-0689 crit. 4, 5
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	for id, cu := range map[string]*cost.CerneUse{
		"F-0001": {Calls: 7, Failed: 2, FailedByCommand: map[string]int{"": 2}, HookBytes: map[string]int{"stop": 9}, Source: cost.CerneUseLocal, SessionsWithoutLog: 1},
		"F-0002": nil,
	} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: day}); err != nil {
			t.Fatal(err)
		}
		body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", cost.Report{ID: id, Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1,
			ByModel: map[string]cost.Counters{"claude-opus-5-5": {Input: 5}}, Cerne: cu})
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
	d, err := FeatureCost(repo, "F-0001")
	if err != nil || d.Report.Cerne == nil || d.Report.Cerne.Calls != 7 || d.Report.Cerne.SessionsWithoutLog != 1 || d.Report.Cerne.FailedByCommand[""] != 2 {
		t.Fatalf("detail cerne = %+v err %v", d.Report.Cerne, err)
	}
	if d, err := FeatureCost(repo, "F-0002"); err != nil || d.Report.Cerne != nil {
		t.Fatalf("an anchor without the block: %+v err %v, want nil", d.Report.Cerne, err)
	}
}

// F-0705 crit. 6: the detail weighs the stamp's unattributed tokens by the
// card's own weights, leaves the card's cost alone, and reads zero with none.
func TestFeatureCostWeighsTheUnattributed(t *testing.T) { // F-0705 crit. 6
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	mine := cost.Counters{Input: 100, CacheCreation: 40, CacheRead: 1000, Output: 10}
	for id, loose := range map[string]cost.Counters{"F-0001": mine, "F-0002": {}} {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: domain.StateImplemented, CreatedAt: day, UpdatedAt: day}); err != nil {
			t.Fatal(err)
		}
		body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", cost.Report{ID: id, Counters: mine, Unattributed: loose, Messages: 1, Sessions: 1})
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
	d, err := FeatureCost(repo, "F-0001")
	if err != nil || d.Weighted == 0 || d.WeightedUnattributed != d.Weighted {
		t.Fatalf("unattributed equal to the card's tokens weighs %v, the card %v, err %v", d.WeightedUnattributed, d.Weighted, err)
	}
	none, err := FeatureCost(repo, "F-0002")
	if err != nil || none.WeightedUnattributed != 0 || none.Weighted != d.Weighted {
		t.Fatalf("no unattributed: %v weighted %v (want %v) err %v", none.WeightedUnattributed, none.Weighted, d.Weighted, err)
	}
}
