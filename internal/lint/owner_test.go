package lint

import (
	"slices"
	"testing"
)

// F-0726 crit. 1: every rule declares who can clear it. A new rule without the
// declaration fails here; silence is never "agent".
func TestEveryRuleHasAnOwner(t *testing.T) {
	person := []string{
		RuleStaleNote, RuleStaleDecision, RuleStalePending, RuleDuplicateLive, RuleReviewDue,
		RuleInstructionInContent, RuleStaleReady, RuleOpenClarification, RuleSpecChangedAfterApproval,
	}
	for _, r := range RuleOrder {
		want := OwnerAgent
		if slices.Contains(person, r) {
			want = OwnerPerson
		}
		if got := Owner(r); got != want {
			t.Errorf("Owner(%s) = %q, want %q: declare it in ownerRules", r, got, want)
		}
	}
	for r := range ownerRules {
		if !slices.Contains(RuleOrder, r) {
			t.Errorf("ownerRules names %s, which is not in RuleOrder", r)
		}
	}
}
