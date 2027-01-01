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
		if !slices.Equal(got[point], want[point]) {
			t.Errorf("%s:\n got  %v\n want %v", point, got[point], want[point])
		}
	}
}
