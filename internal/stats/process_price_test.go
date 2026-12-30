package stats

import (
	"testing"
	"time"
)

// priced sets each sample's sum by the models' weights to half its flat one.
func priced(ss []ProcessSample) []ProcessSample {
	for i := range ss {
		v := oldSum(ss[i].Raw) / 2
		ss[i].Priced = &v
	}
	return ss
}

// F-0776 crit. 8: both sides of a change use one sum. All deliveries split by
// model: both by the models' weights. One without: both by the flat ones, never
// one side each.
func TestProcessComparesBothSidesByOneSum(t *testing.T) {
	m := marker("D-0001", at(40))
	before, after := priced(spread(1000, 10, at(20))), priced(spread(1000, 10, at(41)))
	all := append(append([]ProcessSample{}, before...), after...)
	split := ComputeProcess(all, []Marker{m}, at(200))
	all[0].Priced = nil // one delivery of the before side has no split
	flat := ComputeProcess(all, []Marker{m}, at(200))
	s, f := split.Markers[0], flat.Markers[0]
	if s.OldSum || split.OldSum || !f.OldSum || !flat.OldSum {
		t.Fatalf("old sum: split %v %v, flat %v %v", s.OldSum, split.OldSum, f.OldSum, flat.OldSum)
	}
	// every priced value is half its flat one: each side halves, or neither
	if s.Before.Median*2 != f.Before.Median || s.After.Median*2 != f.After.Median {
		t.Fatalf("split medians %v, %v; flat %v, %v", s.Before.Median, s.After.Median, f.Before.Median, f.After.Median)
	}
}

// F-0776 crit. 6, 8: a side whose unattributed tokens have no split divides
// flat by flat, and says so.
func TestProcessCoverageNeverDividesTwoSums(t *testing.T) {
	ss := priced(spread(1000, 10, at(41)))
	for i := range ss {
		ss[i].Unattributed = ss[i].Raw
	}
	s := side(ss, time.Time{}, time.Time{}, "", true, at(200))
	if !s.UnattributedOldSum || s.Coverage != 0.5 || s.Median*2 != s.UnattributedMedian {
		t.Fatalf("side = %+v", s)
	}
}
