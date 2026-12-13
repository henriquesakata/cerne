package domain

import (
	"slices"
	"testing"
)

// F-0600 crit. 2: the name rule of the commit guard, with or without the dash;
// a word that merely holds letters and digits is no id.
func TestBranchIDs(t *testing.T) {
	for _, tc := range []struct {
		branch string
		want   []string
	}{
		{"fix/b0012-prompt", []string{"B-0012"}},
		{"claude/f-0063-investments", []string{"F-0063"}},
		{"tl-f0074", []string{"F-0074"}},
		{"epic/E0012", []string{"E-0012"}},
		{"feat/F-0600-x-f0600-and-t-0013", []string{"F-0600", "T-0013"}},
		{"release-2026/e2e-run-12345", nil},
		{"main", nil},
	} {
		if got := BranchIDs(tc.branch); !slices.Equal(got, tc.want) {
			t.Errorf("BranchIDs(%q) = %v, want %v", tc.branch, got, tc.want)
		}
	}
}
