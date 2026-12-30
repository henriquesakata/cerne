package models

import (
	"fmt"
	"regexp"
	"strings"
)

// Weights are one model's four rates, in units of one input token of the
// reference model (F-0776), with the date and the page they were read from.
type Weights struct {
	Input         float64 `json:"input"`
	CacheCreation float64 `json:"cache_creation"` // the 5-minute cache write
	// CacheCreation1h is the 1-hour cache write; 0 means one rate only.
	CacheCreation1h float64 `json:"cache_creation_1h,omitempty"`
	CacheRead       float64 `json:"cache_read"`
	Output          float64 `json:"output"`
	AsOf            string  `json:"as_of,omitempty"`
	Source          string  `json:"source,omitempty"`
}

// idSuffix is what a harness adds to a model id without changing the model: a
// context-window tag ("[1m]") and the release date.
var idSuffix = regexp.MustCompile(`(\[[^\]]*\]|-\d{8})+$`)

// sameModel folds an id to the form two spellings of one version share: no
// suffix, and Copilot's dotted version ("4.6") as dashes. The version itself
// stays whole, so 5 and 5-5 never meet.
func sameModel(id string) string {
	return strings.ReplaceAll(idSuffix.ReplaceAllString(strings.ToLower(id), ""), ".", "-")
}

// String reads the rates in one line.
func (w Weights) String() string {
	long := ""
	if w.CacheCreation1h != 0 && w.CacheCreation1h != w.CacheCreation {
		long = fmt.Sprintf(" (1 hour %g)", w.CacheCreation1h)
	}
	return fmt.Sprintf("input %g · cache write %g%s · cache read %g · output %g",
		w.Input, w.CacheCreation, long, w.CacheRead, w.Output)
}

// WeightsOf returns model's weights: the entry with that id, else the one
// entry spelling the same version (F-0776). false for a model with no price.
func (c Catalog) WeightsOf(model string) (Weights, bool) {
	if e, ok := c.Find(model); ok && e.Weights != nil {
		return *e.Weights, true
	}
	want := sameModel(model)
	for _, e := range c.Entries {
		if e.Weights != nil && want != "" && sameModel(e.ID) == want {
			return *e.Weights, true
		}
	}
	return Weights{}, false
}

// priced reports whether all four rates are there.
func (w Weights) priced() bool {
	return w.Input > 0 && w.CacheCreation > 0 && w.CacheRead > 0 && w.Output > 0
}

// ModelWeights are the weights a sum applied to one model; Old marks today's
// flat weights, used for a model the catalog has none for.
type ModelWeights struct {
	Model string `json:"model"`
	Weights
	Old bool `json:"old,omitempty"`
}

// OldWeights are the flat weights every model had before F-0776: the reserve
// for a model with no price, and for a number with no split by model.
func OldWeights() Weights {
	return Weights{Input: 1, CacheCreation: 1.25, CacheRead: 0.1, Output: 5}
}

// Sum is the weighted tokens of the counters; write1h is the part of
// cacheWrite that was written for one hour.
func (w Weights) Sum(input, cacheWrite, write1h, cacheRead, output int64) float64 {
	long := w.CacheCreation1h
	if long == 0 {
		long = w.CacheCreation
	}
	write1h = min(write1h, cacheWrite)
	return float64(input)*w.Input + float64(cacheWrite-write1h)*w.CacheCreation + float64(write1h)*long +
		float64(cacheRead)*w.CacheRead + float64(output)*w.Output
}
