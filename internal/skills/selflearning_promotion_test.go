package skills

import (
	"strings"
	"testing"
)

// F-0663 crit. 10: the self-learning skill carries the promotion bar with its
// default (do not propose), the three conditions together, and keeps the
// command out of the agent's hands.
func TestSelfLearningCarriesThePromotionBar(t *testing.T) {
	var body string
	for _, s := range All() {
		if s.Name == "cerne-self-learning" {
			body = s.Content
		}
	}
	for _, want := range []string{
		"## Skill promotion (the default is: do not propose)",
		"only a person promotes one",
		"**You never run it.**",
		"only when all three hold together",
		"at least two sessions or cards",
		"one card, one Gauntlet round or one outside\n   tool",
		"costs real rework (a broken main, a lost release, an erased\n   edit), not just convenience",
		"Missing any one: do not propose.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("self-learning skill lacks %q", want)
		}
	}
}
