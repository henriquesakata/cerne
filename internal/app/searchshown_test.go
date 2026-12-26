package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/index"
)

func hits(ids string) []index.EntityResult {
	var out []index.EntityResult
	for _, id := range strings.Fields(ids) {
		out = append(out, index.EntityResult{Result: index.Result{EntityID: id}})
	}
	return out
}

// F-0756 crit. 1, 2, 3, 4: three entries in force open the answer, the list
// keeps every other result it had, and the rest of the group closes it.
func TestShownOpensWithThreeThenTheBest(t *testing.T) {
	for name, c := range map[string]struct {
		results, current    string
		weak                bool
		limit               int
		opening, list, rest string
	}{
		"group of three, as before":            {"F1 N1 F2 F3", "N1 N2 N3", false, 2, "N1 N2 N3", "F1 F2", ""},
		"group of four":                        {"F1 F2 F3", "N1 N2 N3 N4", false, 2, "N1 N2 N3", "F1 F2", "N4"},
		"an entry of the group takes no place": {"F1 N4 F2 F3 N5", "N1 N2 N3 N4 N5", false, 2, "N1 N2 N3", "F1 N4 F2", "N5"},
		"past the limit it goes to the rest":   {"F1 F2 N5 F3", "N1 N2 N3 N4 N5", false, 2, "N1 N2 N3", "F1 F2", "N4 N5"},
		"limit of one":                         {"N4 F1 F2", "N1 N2 N3 N4", false, 1, "N1 N2 N3", "N4 F1", ""},
		"no limit":                             {"F1 N4 F2 N1", "N1 N2 N3 N4 N5", false, -1, "N1 N2 N3", "F1 N4 F2", "N5"},
		"weak group, as before":                {"F1 N1 F2 F3", "N1 N2 N3 N4", true, 2, "", "F1 N1", "N2 N3 N4"},
		"nothing in force":                     {"F1 F2 F3", "", false, 2, "", "F1 F2", ""},
	} {
		t.Run(name, func(t *testing.T) {
			opening, list, rest := SearchAnswer{Results: hits(c.results), Current: hits(c.current), Weak: c.weak}.Shown(c.limit)
			for part, p := range map[string]struct {
				got  []index.EntityResult
				want string
			}{"opening": {opening, c.opening}, "list": {list, c.list}, "rest": {rest, c.rest}} {
				var got []string
				for _, r := range p.got {
					got = append(got, r.EntityID)
				}
				if !slices.Equal(got, strings.Fields(p.want)) {
					t.Errorf("%s = %v, want %s", part, got, p.want)
				}
			}
		})
	}
}
