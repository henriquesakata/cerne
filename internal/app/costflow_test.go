package app

import (
	"math"
	"reflect"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
)

// F-0836 crit. 2, 3, 4, 5: the flow adds up, by model, role and level, the
// cards whose every role with a cost is split by model, each by the model's
// own weight, and leaves the others out whole.
func TestCostFlow(t *testing.T) {
	two := work{"builder": {rmSonnet: {"low": 1000, "high": 1000}, rmOpus: {"high": 500}}, "main": {rmOpus: {"high": 1500}}}.report()
	other := work{"other": {rmSonnet: {"low": 400}}, "unknown": {rmOpus: {"low": 100}}}.report()
	idle := builder(rmOpus, "low", 200).report()
	idle.ByRole["judge"] = cost.Counters{} // a role with no cost asks for no split
	noSplit := work{"builder": {rmOpus: {"low": 9000}}, "critic": {rmOpus: {"low": 9000}}}.report()
	delete(noSplit.ByRoleModel, "critic")
	delete(noSplit.ByRoleModelEffort, "critic")
	short := builder(rmOpus, "low", 9000).report() // the split covers half of the role
	short.ByRole["builder"] = cost.Counters{Input: 18000}
	noRole := cost.Report{Counters: cost.Counters{Input: 9000}, Messages: 1, Sessions: 1}

	repo := t.TempDir()
	for i, c := range []rmCard{
		{id: "F-0001", level: "leve", r: two}, {id: "F-0002", level: "leve", r: idle}, {id: "F-0003", r: other},
		{id: "F-0004", level: "leve", r: noSplit}, {id: "F-0005", level: "leve", r: short}, {id: "F-0006", level: "leve", r: noRole},
	} {
		c.day = i
		seedRole(t, repo, c)
	}
	rep := roleCosts(t, repo, CostsQuery{})
	if !rep.OldSum { // F-0836 crit. 4: an old card puts the list in the flat sum, never the flow
		t.Fatal("the fixture must put the rest of the screen in the old sum")
	}
	want := CostFlow{Cards: 3, Weighted: 3500, Rows: []CostFlowRow{
		{Model: rmOpus, Role: "main", Level: "leve", Weighted: 1500, Cards: 1},
		{Model: rmSonnet, Role: "builder", Level: "leve", Weighted: 1000, Cards: 1},
		{Model: rmOpus, Role: "builder", Level: "leve", Weighted: 700, Cards: 2},
		{Model: rmSonnet, Role: "other", Level: "", Weighted: 200, Cards: 1},
		{Model: rmOpus, Role: "unknown", Level: "", Weighted: 100, Cards: 1},
	}}
	if !reflect.DeepEqual(rep.Flow, want) {
		t.Fatalf("flow = %+v\nwant %+v", rep.Flow, want)
	}

	// F-0836 crit. 10: a filter picks the cards, and the flow shows them whole.
	rep = roleCosts(t, repo, CostsQuery{Model: rmSonnet, Level: "leve"})
	if rep.Flow.Cards != 1 || math.Abs(rep.Flow.Weighted-3000) > 1e-6 || len(rep.Flow.Rows) != 3 {
		t.Fatalf("filtered flow = %+v", rep.Flow)
	}
	if rep = roleCosts(t, repo, CostsQuery{Level: "avançado"}); rep.Flow.Cards != 0 || rep.Flow.Rows == nil {
		t.Fatalf("empty flow = %+v, want no card and [] rows", rep.Flow)
	}
}
