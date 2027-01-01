package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	rmSonnet = "claude-sonnet-5-5" // 0.5 per input token
	rmOpus   = "claude-opus-5-5"   // 1 per input token
)

// work is input tokens by role, model and effort ("unknown": none recorded).
type work map[string]map[string]map[string]int64

// report is w as a stamp holds it, every split consistent.
func (w work) report() cost.Report {
	r := cost.Report{Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{}, ByRole: map[string]cost.Counters{},
		ByRoleModel: map[string]map[string]cost.Counters{}, ByRoleModelEffort: map[string]map[string]map[string]cost.Counters{},
		ModelEfforts: map[string][]string{}}
	add := func(c cost.Counters, n int64) cost.Counters { c.Input += n; return c }
	for role, models := range w {
		r.ByRoleModel[role], r.ByRoleModelEffort[role] = map[string]cost.Counters{}, map[string]map[string]cost.Counters{}
		for m, efforts := range models {
			r.ByRoleModelEffort[role][m] = map[string]cost.Counters{}
			for e, n := range efforts {
				r.Counters, r.ByModel[m] = add(r.Counters, n), add(r.ByModel[m], n)
				r.ByRole[role], r.ByRoleModel[role][m] = add(r.ByRole[role], n), add(r.ByRoleModel[role][m], n)
				r.ByRoleModelEffort[role][m][e] = cost.Counters{Input: n}
				if e != "unknown" {
					r.ModelEfforts[m] = append(r.ModelEfforts[m], e)
				}
			}
		}
	}
	return r
}

func builder(model, effort string, n int64) work {
	return work{"builder": {model: {effort: n}}}
}

type rmCard struct {
	id, level string
	day       int // days after rmDay
	r         cost.Report
	gauntlet  string // "vitória", "derrota" or "" for no record
	events    []domain.Event
}

var rmDay = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

func seedRole(t *testing.T, repo string, c rmCard) {
	t.Helper()
	at := rmDay.AddDate(0, 0, c.day)
	if err := store.SaveFeature(repo, store.Feature{ID: c.id, Title: "Card " + c.id, State: domain.StateImplemented, CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	evs := append([]domain.Event{{ID: "done" + c.id, EntityID: c.id, Type: "feature.completed", At: at}}, c.events...)
	for _, ev := range evs {
		if err := store.AppendEvent(repo, ev); err != nil {
			t.Fatal(err)
		}
	}
	doc := "# " + c.id + "\n\n## Resultado\n\nOk.\n"
	if c.gauntlet != "" {
		doc += "\n## Gauntlet\n\nBarra: x — docs/x.md\nRodada 1 — " + c.gauntlet + ": \"x\"\n"
	}
	c.r.ID = c.id
	body, err := cost.Stamp(doc, c.r)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "content", "features", c.id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if c.level != "" {
		if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("# x\n\n**Nível:** "+c.level+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func roleCosts(t *testing.T, repo string, q CostsQuery) CostsReport {
	t.Helper()
	q.Since, q.Until = rmDay, rmDay.AddDate(0, 0, 30)
	rep, err := Costs(repo, q, q.Until)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// groupsOf lists a comparison's groups as "model/effort n".
func groupsOf(c RoleComparison) []string {
	var out []string
	for _, g := range c.Groups {
		out = append(out, fmt.Sprintf("%s/%s %d", g.Model, g.Effort, g.N))
	}
	return out
}

// F-0829 crit. 3: each card enters one group per role: the pair with 80% or
// more of the role's weighted cost, else mixed; a role the new field does not
// cover falls back to the split by model and the model's one effort.
func TestRoleGroupOfEachCard(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	// sonnet weighs half of opus: 160 sonnet = 80, 20 opus = 20
	exact := work{"builder": {rmSonnet: {"medium": 160}, rmOpus: {"low": 20}}}
	below := work{"builder": {rmSonnet: {"medium": 158}, rmOpus: {"low": 21}}}
	twoEfforts := work{"builder": {rmOpus: {"low": 50, "high": 50}}}
	gap := work{"builder": {rmOpus: {"high": 10, "unknown": 90}}}
	oldOne := builder(rmOpus, "high", 100).report()
	oldOne.ByRoleModelEffort = nil
	oldTwo := twoEfforts.report()
	oldTwo.ByRoleModelEffort = nil
	for name, tc := range map[string]struct {
		r    cost.Report
		role string
		want string
	}{
		"80% exactly":            {exact.report(), "builder", rmSonnet + "/medium 1"},
		"below 80%":              {below.report(), "builder", "/ 1"},
		"two efforts":            {twoEfforts.report(), "builder", "/ 1"},
		"mostly no effort":       {gap.report(), "builder", rmOpus + "/unknown 1"},
		"old stamp, one effort":  {oldOne, "builder", rmOpus + "/high 1"},
		"old stamp, two efforts": {oldTwo, "builder", rmOpus + "/unknown 1"},
	} {
		repo := t.TempDir()
		seedRole(t, repo, rmCard{id: "F-0001", level: "padrão", r: tc.r})
		got := groupsOf(roleCosts(t, repo, CostsQuery{}).RoleModels[tc.role])
		if !reflect.DeepEqual(got, []string{tc.want}) {
			t.Errorf("%s: groups = %v, want %q", name, got, tc.want)
		}
	}
}

// F-0829 crit. 4, 8: one level at a time, chosen by the filter or by the most
// measured cards, the tie by the last delivery; every card of the filters is
// counted once, by the first reason that holds.
func TestRoleLevelAndLeftOut(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	one := builder(rmOpus, "high", 100).report()
	noSplit := one
	noSplit.ByRoleModel, noSplit.ByRoleModelEffort = nil, nil
	noRole := work{"main": {rmOpus: {"high": 100}}}.report()
	seedRole(t, repo, rmCard{id: "F-0001", level: "padrão", day: 1, r: one})
	seedRole(t, repo, rmCard{id: "F-0002", level: "avançado", day: 2, r: one})
	seedRole(t, repo, rmCard{id: "F-0003", day: 3, r: noSplit})
	seedRole(t, repo, rmCard{id: "F-0004", level: "avançado", day: 4, r: noSplit})
	seedRole(t, repo, rmCard{id: "F-0005", level: "avançado", day: 5, r: noRole})
	seedRole(t, repo, rmCard{id: "F-0006", level: "leve", day: 6, r: noRole})

	c := roleCosts(t, repo, CostsQuery{}).RoleModels["builder"]
	// one measured each: the tie goes to the level of the last delivered one
	if c.Level != "avançado" || c.Entered != 1 || c.Excluded != (RoleExcluded{NoLevel: 1, OtherLevel: 2, NoSplit: 1, NoRole: 1}) {
		t.Errorf("tie: %q entered %d left %+v", c.Level, c.Entered, c.Excluded)
	}
	c = roleCosts(t, repo, CostsQuery{Level: "padrão"}).RoleModels["builder"]
	if c.Level != "padrão" || c.Entered != 1 || c.Excluded != (RoleExcluded{}) {
		t.Errorf("filtered: %q entered %d left %+v", c.Level, c.Entered, c.Excluded)
	}
	// no card measured in the role: no level, and "other level" does not apply
	c = roleCosts(t, repo, CostsQuery{}).RoleModels["judge"]
	if c.Level != "" || c.Entered != 0 || c.Excluded != (RoleExcluded{NoLevel: 1, NoSplit: 1, NoRole: 4}) || len(c.Groups) != 0 {
		t.Errorf("none measured: %q %d %+v %v", c.Level, c.Entered, c.Excluded, c.Groups)
	}
	c = roleCosts(t, repo, CostsQuery{Level: "unknown"}).RoleModels["builder"]
	if c.Level != "" || c.Entered != 0 || c.Excluded != (RoleExcluded{NoLevel: 1}) {
		t.Errorf("unknown level: %q %d %+v", c.Level, c.Entered, c.Excluded)
	}
}

// F-0829 crit. 5: the role's cost is by each model's weights, also in a list
// an old card puts in the flat sum.
func TestRoleCostKeepsTheModelsWeights(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	old := builder(rmSonnet, "medium", 100).report()
	old.ByModel, old.ByRoleModel, old.ByRoleModelEffort = nil, nil, nil
	seedRole(t, repo, rmCard{id: "F-0001", level: "padrão", r: old})
	seedRole(t, repo, rmCard{id: "F-0002", level: "padrão", r: builder(rmSonnet, "medium", 100).report()})
	rep := roleCosts(t, repo, CostsQuery{})
	g := rep.RoleModels["builder"].Groups
	if !rep.OldSum || len(g) != 1 || g[0].Median != 50 || g[0].Sum != 50 || g[0].Cards[0].Weighted != 50 {
		t.Fatalf("old sum %v, groups %+v", rep.OldSum, g)
	}
}

// F-0829 crit. 6, 10: a group's cost, time, rework, critic finding and judge
// defeat, each over the cards that have the measure, and its cards with every
// pair that worked in the role.
func TestRoleGroupMeasures(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	timed := func(n, main, side int64) cost.Report {
		r := builder(rmOpus, "high", n).report()
		r.Timing = &cost.Timing{ActiveSeconds: main, Sidechain: &cost.SidechainTime{ActiveSeconds: side}}
		return r
	}
	created := func(id string) domain.Event { return domain.Event{ID: "n" + id, EntityID: id, Type: "feature.created"} }
	seedRole(t, repo, rmCard{id: "F-0001", level: "padrão", day: 1, r: timed(10, 100, 20), gauntlet: "derrota",
		events: []domain.Event{created("F-0001"), {ID: "r1", EntityID: "F-0001", Type: "feature.reverted"},
			criticEv("p1", "F-0001", "1", "2", `["a","b"]`)}})
	seedRole(t, repo, rmCard{id: "F-0002", level: "padrão", day: 2, r: timed(30, 300, 0), gauntlet: "vitória",
		events: []domain.Event{created("F-0002"), criticEv("p2", "F-0002", "1", "0", `[]`)}})
	three := work{"builder": {rmOpus: {"high": 90, "low": 6}, rmSonnet: {"medium": 8}}}.report()
	seedRole(t, repo, rmCard{id: "F-0003", level: "padrão", day: 3, r: three})

	rep := roleCosts(t, repo, CostsQuery{})
	g := rep.RoleModels["builder"].Groups[0]
	if g.N != 3 || g.Median != 30 || g.Sum != 140 || !g.Small {
		t.Fatalf("group = %+v", g)
	}
	if g.Time == nil || *g.Time != (RoleTime{Median: 210, N: 2}) {
		t.Errorf("time = %+v", g.Time)
	}
	for name, got := range map[string]struct{ got, want *RolePart }{
		"rework": {g.Rework, &RolePart{With: 1, Of: 2}},
		"critic": {g.Critic, &RolePart{With: 1, Of: 2}},
		"judge":  {g.Judge, &RolePart{With: 1, Of: 2}},
	} {
		if got.got == nil || *got.got != *got.want {
			t.Errorf("%s = %+v, want %+v", name, got.got, got.want)
		}
	}
	last := g.Cards[2]
	if last.ID != "F-0003" || last.Title != "Card F-0003" || last.Weighted != 100 || last.AgentSeconds != nil || last.Rework != nil || len(last.Pairs) != 3 {
		t.Fatalf("card = %+v", last)
	}
	if p := last.Pairs[0]; p.Model != rmOpus || p.Effort != "high" || p.Weighted != 90 || math.Abs(p.Share-0.9) > 1e-9 {
		t.Errorf("first pair = %+v", p)
	}
	if first := g.Cards[0]; first.AgentSeconds == nil || *first.AgentSeconds != 120 || first.Rework == nil || *first.Rework != 1 {
		t.Errorf("first card = %+v", first)
	}
	// none measured: nil, never zero
	seedRole(t, repo, rmCard{id: "F-0004", level: "padrão", day: 4, r: builder(rmSonnet, "low", 10).report()})
	for _, g := range roleCosts(t, repo, CostsQuery{}).RoleModels["builder"].Groups {
		if g.Model == rmSonnet && (g.Time != nil || g.Rework != nil || g.Critic != nil || g.Judge != nil) {
			t.Errorf("unmeasured group = %+v", g)
		}
	}
}

// F-0829 crit. 7: groups with a sample first, then the small ones, then mixed
// and unknown effort, which are no group to compare; two with a sample are.
func TestRoleGroupsOrderAndSample(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo, n := t.TempDir(), 0
	seed := func(k int, w work) {
		for range k {
			n++
			seedRole(t, repo, rmCard{id: fmt.Sprintf("F-%04d", n), level: "padrão", r: w.report()})
		}
	}
	seed(1, builder(rmOpus, "low", 10))
	seed(8, builder(rmOpus, "high", 10))
	seed(9, builder(rmOpus, "unknown", 10))
	seed(10, work{"builder": {rmOpus: {"low": 10, "high": 10}}})
	c := roleCosts(t, repo, CostsQuery{}).RoleModels["builder"]
	want := []string{rmOpus + "/high 8", rmOpus + "/low 1", "/ 10", rmOpus + "/unknown 9"}
	if got := groupsOf(c); !reflect.DeepEqual(got, want) || c.Comparable {
		t.Fatalf("groups = %v comparable %v, want %v, false", got, c.Comparable, want)
	}
	if c.Groups[0].Small || !c.Groups[1].Small || c.Groups[2].Small {
		t.Errorf("small = %+v", c.Groups)
	}
	seed(7, builder(rmOpus, "low", 10))
	if c := roleCosts(t, repo, CostsQuery{}).RoleModels["builder"]; !c.Comparable {
		t.Errorf("two with a sample: not comparable, %v", groupsOf(c))
	}
}

// F-0829 crit. 15: the card's detail lists every combination of role, model
// and effort, with the weighted cost and the part of the role.
func TestFeatureCostCombos(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	three := work{"builder": {rmOpus: {"high": 10, "low": 24}, rmSonnet: {"medium": 132}}, "main": {rmOpus: {"high": 50}}}.report()
	seedRole(t, repo, rmCard{id: "F-0001", r: three})
	old := three
	old.ByRoleModelEffort = nil
	seedRole(t, repo, rmCard{id: "F-0002", r: old})
	none := old
	none.ByRoleModel = nil
	seedRole(t, repo, rmCard{id: "F-0003", r: none})
	combos := func(id string) []string {
		d, err := FeatureCost(repo, id)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range d.Combos {
			out = append(out, fmt.Sprintf("%s %s/%s %.0f %.2f", c.Role, c.Model, c.Effort, c.Weighted, c.Share))
		}
		return out
	}
	want := []string{"builder " + rmSonnet + "/medium 66 0.66", "builder " + rmOpus + "/low 24 0.24",
		"builder " + rmOpus + "/high 10 0.10", "main " + rmOpus + "/high 50 1.00"}
	if got := combos("F-0001"); !reflect.DeepEqual(got, want) {
		t.Errorf("combos = %v\nwant %v", got, want)
	}
	want = []string{"builder " + rmSonnet + "/medium 66 0.66", "builder " + rmOpus + "/unknown 34 0.34", "main " + rmOpus + "/unknown 50 1.00"}
	if got := combos("F-0002"); !reflect.DeepEqual(got, want) {
		t.Errorf("old stamp = %v\nwant %v", got, want)
	}
	// no split by role and model: not measured, in the flat sum
	want = []string{"builder / 166 1.00", "main / 50 1.00"}
	if got := combos("F-0003"); !reflect.DeepEqual(got, want) {
		t.Errorf("no split = %v\nwant %v", got, want)
	}
}

// F-0829 crit. 15, 16: a stamp with no split by role at all is still listed,
// as one unmeasured row in the flat sum; a card with no token is not.
func TestCombosOfACardWithNoRole(t *testing.T) {
	got := RoleCombos(cost.Report{Counters: cost.Counters{Input: 100}}, NewPricer())
	if want := []CostCombo{{Role: "unknown", Weighted: 100, Share: 1}}; !reflect.DeepEqual(got, want) {
		t.Errorf("combos = %+v, want %+v", got, want)
	}
	if got := RoleCombos(cost.Report{}, NewPricer()); got == nil || len(got) != 0 {
		t.Errorf("no token: %+v", got)
	}
}

// F-0829 crit. 3: a card the role backfill completed has a critic the new field
// does not cover: it falls back to the split by model.
func TestRoleGroupAfterBackfillRoles(t *testing.T) {
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	// before the backfill the critic was counted as "other"
	seedRole(t, repo, rmCard{id: "F-0001", level: "padrão", r: work{"builder": {rmOpus: {"high": 100}}, "other": {rmSonnet: {"high": 100}}}.report()})
	critic := cost.Counters{Input: 100}
	body, asResult, err := cost.RolesEdit(repo, "F-0001", false, cost.FeatureRoles{Critic: critic, CriticByModel: map[string]cost.Counters{rmSonnet: critic}})
	if err != nil || !asResult {
		t.Fatalf("roles edit: %v, asResult %v", err, asResult)
	}
	if err := os.WriteFile(filepath.Join(repo, "content", "features", "F-0001", "result.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	r, _ := cost.StampedReport(repo, "F-0001")
	if r.ByRole["critic"] != critic || r.ByRoleModelEffort["critic"] != nil {
		t.Fatalf("fixture: critic %+v, combinations %+v", r.ByRole["critic"], r.ByRoleModelEffort["critic"])
	}
	got := groupsOf(roleCosts(t, repo, CostsQuery{}).RoleModels["critic"])
	if !reflect.DeepEqual(got, []string{rmSonnet + "/high 1"}) {
		t.Errorf("groups = %v", got)
	}
}
