package models

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// F-0776 crit. 1: every current model of the baseline carries its weights,
// their date and their source, and so does every priced older one.
func TestBaselineCarriesWeights(t *testing.T) {
	for _, e := range Baseline().Entries {
		w := e.Weights
		if w == nil {
			t.Errorf("%s: no weights", e.ID)
			continue
		}
		if w.Input <= 0 || w.CacheCreation <= 0 || w.CacheCreation1h <= 0 || w.CacheRead <= 0 || w.Output <= 0 {
			t.Errorf("%s: weights %+v", e.ID, w)
		}
		if w.AsOf == "" || w.Source == "" {
			t.Errorf("%s: no date or source: %+v", e.ID, w)
		}
	}
}

// F-0776 crit. 1: the current models the catalog lacked are in it.
func TestBaselineHasTheModelsItLacked(t *testing.T) {
	for id, effort := range map[string]string{"claude-fable-5-2": "high", "claude-opus-5-6": "medium", "claude-sonnet-5-6": "medium"} {
		e, ok := Baseline().Find(id)
		if !ok || e.Visibility != Current || e.DefaultEffort != effort || len(e.Efforts) != 5 {
			t.Errorf("%s = %+v, %v", id, e, ok)
		}
	}
}

// F-0776 crit. 2, 3: an alias, a dated id or a suffixed one reaches its own
// version and never another; another vendor's model has no weights.
func TestWeightsOfMatchesOneVersionOnly(t *testing.T) {
	c := Baseline()
	of := func(id string) Weights { w, _ := c.WeightsOf(id); return w }
	for alias, id := range map[string]string{
		"claude-opus-5[1m]":          "claude-opus-5",
		"claude-opus-5-5-20260101":   "claude-opus-5-5",
		"claude-sonnet-4.6":          "claude-sonnet-4-6",
		"claude-haiku-4-5":           "claude-haiku-4-5-20251001",
		"claude-sonnet-4-5-20250929": "claude-sonnet-4-5-20250929",
	} {
		if of(alias) != of(id) || of(alias) == (Weights{}) {
			t.Errorf("%s = %+v, want the weights of %s", alias, of(alias), id)
		}
	}
	if of("claude-opus-5") == of("claude-opus-5-5") {
		t.Error("two versions share a test value: the matching cannot be checked")
	}
	for _, id := range []string{"claude-opus-5-9", "claude-opus", "gpt-5.1", "", "unknown", "claude-opus-4-20250514"} {
		if w, ok := c.WeightsOf(id); ok {
			t.Errorf("%q has weights %+v", id, w)
		}
	}
}

// F-0776 crit. 1: a global file without weights keeps the baseline's, a
// hand-set price wins, and a listing refresh erases neither.
func TestWeightsSurviveTheGlobalLayer(t *testing.T) {
	dir := t.TempDir()
	global := `{"entries":[{"id":"claude-opus-5-5","label":"mine"},
	 {"id":"claude-sonnet-5-5","weights":{"input":9,"cache_creation":9,"cache_read":9,"output":9}}]}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}
	listed := func(context.Context) ([]Entry, error) { return listedAll("anthropic"), nil }
	if _, err := Refresh(context.Background(), dir, "anthropic", listed, now); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	base, _ := Baseline().WeightsOf("claude-opus-5-5")
	if w, ok := c.WeightsOf("claude-opus-5-5"); !ok || w != base {
		t.Errorf("opus = %+v, want the baseline's %+v", w, base)
	}
	if w, _ := c.WeightsOf("claude-sonnet-5-5"); w.Input != 9 {
		t.Errorf("sonnet = %+v, want the hand-set price", w)
	}
}

// F-0776 crit. 1: a price with a rate missing is refused, never read as free.
func TestPartialWeightsAreMalformed(t *testing.T) {
	_, err := parseLayer("x", []byte(`{"entries":[{"id":"m","weights":{"input":1}}]}`))
	if err == nil {
		t.Fatal("partial weights accepted")
	}
}
