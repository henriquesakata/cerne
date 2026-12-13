package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

func TestWorkCostRoundTrip(t *testing.T) {
	dir := t.TempDir()
	secs := int64(90)
	in := Work{ID: "W-0001", State: domain.WorkDone, Cost: &WorkCost{
		Input: 1, CacheCreation: 2, CacheRead: 3, Output: 4, Weighted: 5.5,
		ByModel: map[string]float64{"m": 5.5}, ActiveSeconds: &secs,
		MeasuredAt: time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC),
	}}
	if err := SaveWork(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadWork(dir, "W-0001")
	if err != nil {
		t.Fatal(err)
	}
	if out.Cost == nil || out.Cost.Output != 4 || out.Cost.Weighted != 5.5 || *out.Cost.ActiveSeconds != 90 || out.Cost.ByModel["m"] != 5.5 {
		t.Fatalf("cost lost on round trip: %+v", out.Cost)
	}
}

func TestWorkWithoutCostWritesNoKey(t *testing.T) {
	dir := t.TempDir()
	if err := SaveWork(dir, Work{ID: "W-0002", State: domain.WorkActive}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "entities", "works", "W-0002.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "cost") {
		t.Fatalf("a work without cost must not write the key: %s", b)
	}
}
