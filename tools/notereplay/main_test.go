package main

import (
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
)

// F-0748 crit. 13: a call brings at most three notes, the most specific first,
// each once; what the cap left out comes on the next one.
func TestReplay(t *testing.T) {
	notes := []note{
		{"N-0001", []string{"bash:git"}}, {"N-0002", []string{"bash:git tag"}}, {"N-0003", []string{"bash:git tag"}},
		{"N-0004", []string{"bash:git tag", "edit:src/**"}}, {"N-0005", []string{"edit:src/a.go"}}, {"N-0006", nil}, {"N-0007", []string{"always"}},
	}
	a := cost.Actions{Commands: []string{"git tag v1"}, Edits: []cost.Edit{{Path: "src/a.go"}}}
	if got, want := replay(a, notes), []string{"N-0004", "N-0003", "N-0002", "N-0005"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	a.Commands = append(a.Commands, "git status")
	if got := replay(a, notes); !slices.Contains(got, "N-0001") {
		t.Errorf("the one the cap left out never comes: %v", got)
	}
}
