package app

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0731 crit. 6
func TestWorkCosts_MarksTheDreamingPassesAndListsTheAPIOnes(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	for _, id := range []string{"W-0001", "W-0002"} {
		if err := store.SaveWork(repo, store.Work{ID: id, Title: id, State: domain.WorkDone, CreatedAt: dreamT0, UpdatedAt: dreamT0,
			Cost: &store.WorkCost{Input: 10, Output: 5, Weighted: 100, MeasuredAt: dreamT0}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []domain.Event{
		dreamEv(dreamT0, "dream", "dream.notes_ingested", map[string]string{"mode": "delegation", "work": "W-0001", "pass": "p"}),
		dreamEv(dreamT0.Add(time.Minute), "dream", "dream.ingested", map[string]string{"mode": "byo-key", "model": "m-1", "input_tokens": "100", "output_tokens": "10"}),
		dreamEv(dreamT0.Add(2*time.Minute), "dream", "dream.ingested", map[string]string{"mode": "byo-key", "unmeasured": "no usage"}),
		dreamEv(dreamT0.AddDate(0, -2, 0), "dream", "dream.ingested", map[string]string{"mode": "byo-key", "input_tokens": "1", "output_tokens": "1"}),
		dreamEv(dreamT0.Add(3*time.Minute), "dream", "dream.ingested", map[string]string{"read": "3"}), // an older event: no cost recorded
	} {
		if err := store.AppendEvent(repo, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := WorkCosts(repo, dreamT0.Truncate(24*time.Hour), dreamT0.Truncate(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]string{}
	var api []WorkCostRow
	for _, w := range got.Works {
		if w.ID == "" {
			api = append(api, w)
			continue
		}
		marks[w.ID] = w.Dream
	}
	if marks["W-0001"] != "notes" || marks["W-0002"] != "" {
		t.Errorf("marks = %v", marks)
	}
	want := cost.OldWeighted(cost.Counters{Input: 100, Output: 10})
	if len(api) != 2 || api[0].Unmeasured != "no usage" || api[1].Weighted != want || api[1].Tokens != 110 || api[1].Dream != "sessions" || api[1].WeightedByModel["m-1"] != want {
		t.Fatalf("API rows = %+v", api)
	}
	if got.Weighted != 200+want || got.Tokens != 30+110 || got.Closed != 4 || got.Measured != 3 || len(got.Models) != 1 {
		t.Errorf("totals = %+v", got)
	}
}

// F-0731 crit. 7, 12
func TestUsage_HasADreamingBlockOnceAPassRan(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	got, err := Usage(repo, t.TempDir(), dreamT0, 7)
	if err != nil || got.Dream != nil {
		t.Fatalf("no pass ever: %+v, %v", got.Dream, err)
	}
	if err := store.AppendEvent(repo, dreamEv(dreamT0.Add(-time.Hour), "dream", "dream.ingested", map[string]string{"read": "3"})); err != nil {
		t.Fatal(err)
	}
	if got, err = Usage(repo, t.TempDir(), dreamT0, 7); err != nil || got.Dream == nil || len(got.Dream.Passes) != 1 {
		t.Fatalf("one pass in the period: %+v, %v", got.Dream, err)
	}
	// it ran before the period: the block stays, with nothing in it
	if got, err = Usage(repo, t.TempDir(), dreamT0.AddDate(0, 1, 0), 7); err != nil || got.Dream == nil || len(got.Dream.Passes) != 0 {
		t.Fatalf("a pass before the period: %+v, %v", got.Dream, err)
	}
}

// F-0731 crit. 6: an API pass carries its model and counts in the totals'
// works; a work open before a pass says it is not only dreaming.
func TestWorkCosts_APIModelAndSharedWorks(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	for _, id := range []string{"W-0001", "W-0002"} {
		if err := store.SaveWork(repo, store.Work{ID: id, Title: id, State: domain.WorkDone, CreatedAt: dreamT0, UpdatedAt: dreamT0,
			Cost: &store.WorkCost{Input: 10, Weighted: 100, MeasuredAt: dreamT0}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []domain.Event{
		dreamEv(dreamT0, "dream", "dream.ingested", map[string]string{"mode": "delegation", "work": "W-0001"}),
		dreamEv(dreamT0, "dream", "dream.notes_ingested", map[string]string{"mode": "delegation", "work": "W-0002", "shared": "true"}),
		dreamEv(dreamT0.Add(time.Minute), "dream", "dream.ingested", map[string]string{"mode": "byo-key", "model": "m-1", "input_tokens": "100", "output_tokens": "10"}),
		dreamEv(dreamT0.Add(2*time.Minute), "dream", "dream.ingested", map[string]string{"mode": "byo-key", "unmeasured": "no usage"}),
	} {
		if err := store.AppendEvent(repo, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := WorkCosts(repo, dreamT0.Truncate(24*time.Hour), dreamT0.Truncate(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.Closed != 4 || got.Measured != 3 {
		t.Errorf("closed %d, measured %d; want 4 and 3", got.Closed, got.Measured)
	}
	for _, w := range got.Works {
		if w.ID == "" && w.Unmeasured == "" && w.Model != "m-1" {
			t.Errorf("API row = %+v", w)
		}
		if w.DreamShared != (w.ID == "W-0002") {
			t.Errorf("row %q: shared = %v", w.ID, w.DreamShared)
		}
	}
}
