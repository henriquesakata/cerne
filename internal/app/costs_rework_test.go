package app

import (
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func reworkEv(id, typ, entity string, payload map[string]string) domain.Event {
	return domain.Event{ID: id, EntityID: entity, Type: typ, Payload: payload}
}

// The detail carries the process panel's rework, by the same function: a
// spec amendment and a renewed approval count, a cost stamp does not.
func TestFeatureCostRework(t *testing.T) { // F-0691 crit. 1, 3
	c := newCriticFixture(t)
	c.card("F-0001", "", nil,
		reworkEv("w1", "feature.created", "F-0001", nil),
		reworkEv("w2", "feature.approved", "F-0001", nil),
		reworkEv("w3", "feature.doc_edited", "F-0001", map[string]string{"doc": "spec", "reason": "tighten criterion 2"}),
		reworkEv("w4", "feature.doc_edited", "F-0001", map[string]string{"doc": "result", "reason": "cost stamp (F-0309)"}),
		reworkEv("w5", "feature.approved", "F-0001", nil),
		reworkEv("w6", "feature.reverted", "F-0001", nil),
	)
	d, err := FeatureCost(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	r := d.Rework
	if r == nil || r.Total != 3 || r.Amendments["spec"] != 1 || r.Amendments["result"] != 0 || r.Renewed != 1 || r.Reverts != 1 {
		t.Fatalf("rework = %+v", r)
	}
	want := reworkOf(c.events())["F-0001"]
	if r.Total != want.Total() || r.Renewed != want.Renewed || r.Reverts != want.Reverts || r.Amendments["spec"] != want.Amendments["spec"] {
		t.Errorf("detail %+v differs from the panel's %+v", r, want)
	}
}

// A card with no rework event is a measured zero; one with no
// feature.created is not measured (null).
func TestFeatureCostReworkZeroAndLegacy(t *testing.T) { // F-0691 crit. 2, 3
	c := newCriticFixture(t)
	c.card("F-0001", "", nil, reworkEv("w1", "feature.created", "F-0001", nil))
	c.card("F-0002", "", nil)
	d, err := FeatureCost(c.repo, "F-0001")
	if err != nil || d.Rework == nil || d.Rework.Total != 0 {
		t.Errorf("measured zero = %+v %v", d.Rework, err)
	}
	if d2, err := FeatureCost(c.repo, "F-0002"); err != nil || d2.Rework != nil {
		t.Errorf("legacy = %+v %v", d2.Rework, err)
	}
}

func (c *criticFixture) events() []domain.Event {
	c.t.Helper()
	evs, err := store.ReadEvents(c.repo)
	if err != nil {
		c.t.Fatal(err)
	}
	return evs
}
