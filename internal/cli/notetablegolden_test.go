package cli

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

var sampleIDRe = regexp.MustCompile(`N-\d{4}`)

// tableChange is what the table changes at one point of the sample: the notes
// that no longer come and the ones that now do, each with the criterion.
type tableChange struct {
	gone, came map[string]int
}

var tableChanges = map[string]tableChange{
	"edit":    {came: map[string]int{"N-0031": 4}}, // two noise answers hold no rule
	"command": {came: map[string]int{"N-0041": 4}},
	"prompt0": {came: map[string]int{"N-0052": 4, "N-0053": 2}}, // a rule; one sibling's noise
	"package": {
		gone: map[string]int{"N-0011": 3, "N-0014": 3, "N-0019": 3}, // not above 3.5
		came: map[string]int{"N-0017": 2},                           // one sibling's noise
	},
	"package-left": {
		gone: map[string]int{"N-0017": 2},
		came: map[string]int{"N-0011": 8, "N-0014": 8, "N-0019": 8},
	},
	"list": {
		gone: map[string]int{"N-0011": 3, "N-0014": 3, "N-0019": 3}, // not above 3.5
		came: map[string]int{"N-0017": 2, "N-0018": 2},              // a sibling's noise, left unread
	},
	"list-left": {
		gone: map[string]int{"N-0017": 2, "N-0018": 2},
		came: map[string]int{"N-0011": 8, "N-0014": 8, "N-0019": 8},
	},
}

var updateNoteTable = flag.Bool("update-note-table", false, "rewrite internal/cli/testdata/f0819")

// F-0819 crit. 9: at each of the six points the sample backend gets the notes
// the version before the table gave it, in the same order, but the ones the
// criteria named here change. The golden file was recorded by that version:
// commit 133273668 (main before F-0819), with this file and
// notetablesample_test.go added and no other change, by
// `go test ./internal/cli -run TestNoteTableKeepsTheRest -update-note-table`.
// Never record it again to make this test pass.
func TestNoteTableKeepsTheRest(t *testing.T) {
	got := newTableSample(t).points(t)
	path := filepath.Join("testdata", "f0819", "points.golden.json")
	if *updateNoteTable {
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]string
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	for point := range want {
		c := tableChanges[point]
		for id, crit := range c.gone {
			if !slices.Contains(want[point], id) || slices.Contains(got[point], id) {
				t.Errorf("%s: %s should be gone (criterion %d): %v", point, id, crit, got[point])
			}
		}
		for id, crit := range c.came {
			if slices.Contains(want[point], id) || !slices.Contains(got[point], id) {
				t.Errorf("%s: %s should have come (criterion %d): %v", point, id, crit, got[point])
			}
		}
		// Everything else: the same notes in the same order.
		rest := func(ids []string, changed map[string]int) []string {
			return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { _, ok := changed[id]; return ok })
		}
		if g, w := rest(got[point], c.came), rest(want[point], c.gone); !slices.Equal(g, w) {
			t.Errorf("%s:\n got  %v\n want %v", point, g, w)
		}
	}
}
