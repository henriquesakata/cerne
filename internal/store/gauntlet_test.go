package store

import (
	"errors"
	"testing"
)

func TestGauntletHistoryRoundTrip(t *testing.T) { // F-0594 crit. 1
	dir := t.TempDir()
	if _, err := LoadGauntlet(dir, "F-0001"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no record: err=%v", err)
	}
	want := GauntletHistory{ID: "F-0001", Passes: []GauntletPass{{N: 1, Head: "abc", At: "2026-12-12T10:00:00Z", Notes: "n1\n"}}}
	if err := SaveGauntlet(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadGauntlet(dir, "F-0001")
	if err != nil || len(got.Passes) != 1 || got.Passes[0] != want.Passes[0] || got.ID != "F-0001" {
		t.Errorf("got %+v, %v", got, err)
	}
}
