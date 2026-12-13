package gauntlet

import (
	"slices"
	"testing"
)

func series(majors ...int) []PassMajors {
	var ps []PassMajors
	for i, m := range majors {
		ps = append(ps, PassMajors{N: i + 1, Majors: m})
	}
	return ps
}

// F-0595 crit. 1, 2 and 3.
func TestConverging(t *testing.T) {
	for _, tc := range []struct {
		name    string
		passes  []PassMajors
		verdict string
		want    bool
	}{
		{"win, three passes of at most one major", series(5, 1, 0, 1), "win", true},       // crit. 1
		{"tie counts as the bar beaten", series(1, 1, 1), "tie", true},                    // crit. 1
		{"one of the last three found two majors", series(1, 2, 1), "win", false},         // crit. 2
		{"only two passes", series(0, 0), "win", false},                                   // crit. 2
		{"the window is the last three, not the first", series(0, 0, 0, 3), "win", false}, // crit. 2
		{"loss", series(0, 0, 0), "loss", false},                                          // crit. 3
		{"no round", series(0, 0, 0), "", false},                                          // crit. 3
		{"exempt bar", series(0, 0, 0), "exempt", false},                                  // crit. 3
	} {
		got, ok := Converging(tc.passes, tc.verdict)
		if ok != tc.want {
			t.Errorf("%s: ok = %v, want %v", tc.name, ok, tc.want)
		}
		if ok && !slices.Equal(got, tc.passes[len(tc.passes)-3:]) {
			t.Errorf("%s: window = %v, want the last three", tc.name, got)
		}
	}
}

// F-0595 crit. 5: the E-0004 series with the judge's win recorded; the line
// shows after exactly these passes.
func TestConvergingE0004Series(t *testing.T) {
	f0080 := []PassMajors{{1, 3}, {3, 4}, {4, 3}, {5, 1}, {6, 1}, {7, 1}, {8, 0}, {9, 1}, {10, 2}, {11, 1}, {12, 2}, {13, 2}, {14, 1}, {15, 0}}
	for _, tc := range []struct {
		name   string
		passes []PassMajors
		shows  []int // the pass numbers after which the line shows
	}{
		{"F-0080", f0080, []int{7, 8, 9}},
		{"F-0077", series(15, 9, 1, 1, 1, 1, 1, 0, 0, 0), []int{5, 6, 7, 8, 9, 10}},
		{"F-0073", series(10, 5, 8, 5, 0), nil},
	} {
		var shown []int
		for i := range tc.passes {
			if _, ok := Converging(tc.passes[:i+1], "win"); ok {
				shown = append(shown, tc.passes[i].N)
			}
		}
		if !slices.Equal(shown, tc.shows) {
			t.Errorf("%s: line shows after passes %v, want %v", tc.name, shown, tc.shows)
		}
	}
}
