package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// criticFixture seeds a delivered, stamped card with a level and components,
// plus the critic-pass events given.
type criticFixture struct {
	t    *testing.T
	repo string
	day  time.Time
}

func newCriticFixture(t *testing.T) *criticFixture {
	return &criticFixture{t: t, repo: t.TempDir(), day: time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *criticFixture) card(id, level string, components []string, passes ...domain.Event) {
	c.t.Helper()
	f := store.Feature{ID: id, Title: id, State: domain.StateImplemented, Components: components, CreatedAt: c.day, UpdatedAt: c.day}
	if err := store.SaveFeature(c.repo, f); err != nil {
		c.t.Fatal(err)
	}
	evs := append([]domain.Event{{ID: "c" + id, EntityID: id, Type: "feature.completed", At: c.day}}, passes...)
	for _, ev := range evs {
		if err := store.AppendEvent(c.repo, ev); err != nil {
			c.t.Fatal(err)
		}
	}
	body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", cost.Report{ID: id, Messages: 1, Sessions: 1, Counters: cost.Counters{Input: 10}})
	if err != nil {
		c.t.Fatal(err)
	}
	dir := filepath.Join(c.repo, "content", "features", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
		c.t.Fatal(err)
	}
	if level != "" {
		spec := "# " + id + "\n\n**Nível:** " + level + "\n"
		if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(spec), 0o644); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *criticFixture) costs() CostsReport {
	c.t.Helper()
	rep, err := Costs(c.repo, CostsQuery{Since: c.day, Until: c.day}, c.day)
	if err != nil {
		c.t.Fatal(err)
	}
	return rep
}

// The list carries the sums over the passes (a regravada pass counts once);
// a card with no critic event reads null, never zero; the detail carries the texts.
func TestCostsCritic(t *testing.T) { // F-0688 crit. 1, 5
	c := newCriticFixture(t)
	two := criticEv("e3", "F-0001", "1", "2", `["new"]`)
	two.Payload["refuted"] = `["r"]`
	c.card("F-0001", "", nil,
		criticEv("e1", "F-0001", "1", "1", `["old"]`), two,
		func() domain.Event {
			e := criticEv("e4", "F-0001", "2", "1", `[]`)
			e.Payload["limits"] = `["l"]`
			return e
		}())
	c.card("F-0002", "", nil)
	rep := c.costs()
	got := map[string]*CostCritic{}
	for _, f := range rep.Features {
		got[f.ID] = f.Critic
	}
	want := CostCritic{Passes: 2, Majors: 3, Fixed: 1, Refuted: 1, Limits: 1}
	if got["F-0001"] == nil || *got["F-0001"] != want {
		t.Fatalf("F-0001 critic = %+v, want %+v", got["F-0001"], want)
	}
	if got["F-0002"] != nil {
		t.Fatalf("F-0002 critic = %+v, want nil", got["F-0002"])
	}
	b, _ := json.Marshal(rep.Features[1])
	if !json.Valid(b) || !strings.Contains(string(b), `"critic":null`) {
		t.Errorf("no record must encode as null: %s", b)
	}
	d, err := FeatureCost(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if d.Critic == nil || *d.Critic != want || len(d.CriticPasses) != 2 || d.CriticPasses[0].Fixed[0] != "new" || d.CriticPasses[1].Limits[0] != "l" {
		t.Errorf("detail = %+v %+v", d.Critic, d.CriticPasses)
	}
	if d2, err := FeatureCost(c.repo, "F-0002"); err != nil || d2.Critic != nil || len(d2.CriticPasses) != 0 {
		t.Errorf("no record detail = %+v %+v %v", d2.Critic, d2.CriticPasses, err)
	}
}

// Medians of the majors per level and per component, over the cards with a
// record: a two-component card counts in both, no level / no component are
// their own cuts, a card with no record stays out.
func TestCostsCriticCuts(t *testing.T) { // F-0688 crit. 4, 5
	c := newCriticFixture(t)
	pass := func(id string, majors string) domain.Event { return criticEv("p"+id, id, "1", majors, "[]") }
	fix := func(id string, majors string) domain.Event {
		e := pass(id, majors)
		e.Payload["limits"] = `["` + strings.Repeat("x", 1) + `"]`
		if majors == "3" {
			e.Payload["limits"] = `["a","b","c"]`
		}
		return e
	}
	c.card("F-0001", "leve", []string{"app"}, fix("F-0001", "1"))
	c.card("F-0002", "leve", []string{"app", "ui"}, fix("F-0002", "3"))
	c.card("F-0003", "", nil, fix("F-0003", "1"))
	c.card("F-0004", "leve", []string{"app"}) // no record
	rep := c.costs()
	lv := map[string]CostCriticCut{}
	for _, x := range rep.CriticByLevel {
		lv[x.Value] = x
	}
	if lv["leve"].N != 2 || lv["leve"].Median != 2 || lv["unknown"].N != 1 || lv["unknown"].Median != 1 || len(lv) != 2 {
		t.Errorf("by level = %+v", rep.CriticByLevel)
	}
	co := map[string]CostCriticCut{}
	for _, x := range rep.CriticByComponent {
		co[x.Value] = x
	}
	if co["app"].N != 2 || co["app"].Median != 2 || co["ui"].N != 1 || co["ui"].Median != 3 ||
		co["unknown"].N != 1 || co["unknown"].Median != 1 || len(co) != 3 {
		t.Errorf("by component = %+v", rep.CriticByComponent)
	}
}

// A malformed critic event spoils only its own card: Costs, the other cards'
// detail and CriticPasses of a healthy card go on; the bad card reads "no
// record" on the screen and CriticPasses of it still returns the error.
func TestCriticMalformedEventIsolated(t *testing.T) { // F-0688 crit. 1, 5
	c := newCriticFixture(t)
	c.card("F-0001", "leve", nil, criticEv("e1", "F-0001", "1", "1", `["a"]`))
	c.card("F-0004", "leve", nil, criticEv("e2", "F-0004", "x", "1", `["b"]`))
	rep := c.costs()
	got := map[string]*CostCritic{}
	for _, f := range rep.Features {
		got[f.ID] = f.Critic
	}
	if got["F-0001"] == nil || got["F-0001"].Majors != 1 || got["F-0004"] != nil {
		t.Errorf("critic = %+v / %+v", got["F-0001"], got["F-0004"])
	}
	if d, err := FeatureCost(c.repo, "F-0001"); err != nil || d.Critic == nil {
		t.Errorf("FeatureCost F-0001 = %+v, %v", d.Critic, err)
	}
	if d, err := FeatureCost(c.repo, "F-0004"); err != nil || d.Critic != nil {
		t.Errorf("FeatureCost F-0004 = %+v, %v", d.Critic, err)
	}
	if p, err := CriticPasses(c.repo, "F-0001"); err != nil || len(p) != 1 {
		t.Errorf("CriticPasses F-0001 = %+v, %v", p, err)
	}
	if _, err := CriticPasses(c.repo, "F-0004"); err == nil {
		t.Error("CriticPasses F-0004: want the error")
	}
}

// The cuts follow the filter, the level scale order and a component named twice counts once.
func TestCostsCriticCutsFilterAndOrder(t *testing.T) { // F-0688 crit. 4
	c := newCriticFixture(t)
	p := func(id string) domain.Event { return criticEv("p"+id, id, "1", "1", `["x"]`) }
	c.card("F-0001", "avançado", []string{"app", "app"}, p("F-0001"))
	c.card("F-0002", "leve", []string{"ui"}, p("F-0002"))
	c.card("F-0003", "padrão", []string{"ui"}, p("F-0003"))
	rep := c.costs()
	var order []string
	for _, x := range rep.CriticByLevel {
		order = append(order, x.Value)
	}
	if strings.Join(order, ",") != "leve,padrão,avançado" {
		t.Errorf("level order = %v", order)
	}
	for _, x := range rep.CriticByComponent {
		if x.Value == "app" && x.N != 1 {
			t.Errorf("a component named twice counts %d, want 1", x.N)
		}
	}
	filtered, err := Costs(c.repo, CostsQuery{Since: c.day, Until: c.day, Level: "leve"}, c.day)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.CriticByLevel) != 1 || filtered.CriticByLevel[0].Value != "leve" ||
		len(filtered.CriticByComponent) != 1 || filtered.CriticByComponent[0].Value != "ui" || filtered.CriticByComponent[0].N != 1 {
		t.Errorf("filtered cuts = %+v %+v", filtered.CriticByLevel, filtered.CriticByComponent)
	}
}

// A level string outside the scale still gets its cut, after the scale and before unknown.
func TestCriticCutsOtherLevel(t *testing.T) { // F-0688 crit. 4
	fs := []CostFeature{
		{ID: "F-0001", Level: "zeta", Critic: &CostCritic{Majors: 1}},
		{ID: "F-0002", Level: "", Critic: &CostCritic{Majors: 1}},
		{ID: "F-0003", Level: "leve", Critic: &CostCritic{Majors: 1}},
		{ID: "F-0004", Level: "alfa", Critic: &CostCritic{Majors: 1}},
	}
	lv, _ := criticCuts(fs, map[string]store.Feature{})
	var order []string
	for _, x := range lv {
		order = append(order, x.Value)
	}
	if strings.Join(order, ",") != "leve,alfa,zeta,unknown" {
		t.Errorf("order = %v", order)
	}
}

// Each cut carries the sum of majors over its cards, a card once per cut.
func TestCostsCriticCutsMajorsSum(t *testing.T) { // F-0688 crit. 4
	c := newCriticFixture(t)
	c.card("F-0001", "leve", []string{"app", "app"}, criticEv("p1", "F-0001", "1", "1", `["x"]`))
	c.card("F-0002", "leve", []string{"app", "ui"}, criticEv("p2", "F-0002", "1", "3", `["a","b","c"]`))
	c.card("F-0003", "padrão", nil, criticEv("p3", "F-0003", "1", "2", `["a","b"]`))
	rep := c.costs()
	sum := func(cuts []CostCriticCut) map[string]int {
		m := map[string]int{}
		for _, x := range cuts {
			m[x.Value] = x.Majors
		}
		return m
	}
	lv, co := sum(rep.CriticByLevel), sum(rep.CriticByComponent)
	if lv["leve"] != 4 || lv["padrão"] != 2 || co["app"] != 4 || co["ui"] != 3 || co["unknown"] != 2 {
		t.Errorf("sums: levels %v components %v", lv, co)
	}
}
