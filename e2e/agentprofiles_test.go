package e2e_test

import (
	"os"
	"strings"
	"testing"
)

// F-0608 crit. 1, 2, 3: the reviewer profile reads the delivery without
// touching the checkout it was opened in.
func TestReviewerProfileReadsWithoutCheckout(t *testing.T) {
	b, err := os.ReadFile("../.claude/agents/code-reviewer.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	find := func(prefix string) string {
		for _, l := range lines {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		t.Fatalf("profile has no line starting %q", prefix)
		return ""
	}

	step1 := find("1. ")
	for _, want := range []string{"git diff <base>..<head>", "git show <head>:"} {
		if !strings.Contains(step1, want) {
			t.Errorf("step 1 lacks %q", want)
		}
	}

	step3 := find("3. ")
	for _, want := range []string{"git worktree add --detach", "git worktree remove", "name the directory"} {
		if !strings.Contains(step3, want) {
			t.Errorf("step 3 lacks %q", want)
		}
	}

	banned := []string{"git checkout", "git switch", "git stash", "git reset"}
	rules := 0
	for _, l := range lines {
		var hit []string
		for _, c := range banned {
			if strings.Contains(l, c) {
				hit = append(hit, c)
			}
		}
		switch {
		case len(hit) == 0:
		case len(hit) == len(banned) && strings.Contains(l, "Never"):
			rules++
			for _, want := range []string{"in the directory you were opened in", "belongs to another session"} {
				if !strings.Contains(l, want) {
					t.Errorf("rule lacks %q", want)
				}
			}
		default:
			t.Errorf("line cites %v outside the rule: %q", hit, l)
		}
	}
	if rules != 1 {
		t.Errorf("want exactly one rule line forbidding the four commands, got %d", rules)
	}
}
