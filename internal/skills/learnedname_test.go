package skills

import (
	"errors"
	"strings"
	"testing"
)

// F-0663 crit. 3, 9
func TestLearnedNameFollowsAgentSkillsRules(t *testing.T) {
	long := strings.Repeat("a", 64-len(learnedPrefix))
	tests := []struct {
		in      string
		want    string
		wantErr error
	}{
		{"Tag a release", "learned-tag-a-release", nil},
		{"Rebase com açúcar", "learned-rebase-com-acucar", nil},
		{"fix --flag  now", "learned-fix-flag-now", nil},
		{"  -edges-  ", "learned-edges", nil},
		{long, "learned-" + long, nil},
		{long + "a", "", ErrSkillNameTooLong},
		{"", "", ErrSkillNameEmpty},
		{"!!! ???", "", ErrSkillNameEmpty},
	}
	for _, tc := range tests {
		got, err := LearnedName(tc.in)
		if !errors.Is(err, tc.wantErr) || got != tc.want {
			t.Errorf("LearnedName(%q) = %q, %v; want %q, %v", tc.in, got, err, tc.want, tc.wantErr)
		}
		if strings.Contains(got, "--") {
			t.Errorf("%q has doubled hyphens", got)
		}
	}
}
