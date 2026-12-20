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
		spec := "# " + id + "\n\n## Nível\n\n" + level + "\n"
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
		func() domain.Event { e := criticEv("e4", "F-0001", "2", "1", `[]`); e.Payload["limits"] = `["l"]`; return e }())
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
