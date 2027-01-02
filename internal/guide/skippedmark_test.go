package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The mark half of the criterion: the guide and the skill say it proves nothing.
// F-0833 crit. 13
func TestGuideAndSkillSayASkippedTestProvesNothing(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "why does a marked test that is skipped not prove the criterion", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "always skipped") || !strings.Contains(got[0].Text, "proves nothing") {
		t.Errorf("guide rank 1 = %+v", got)
	}
	skill, err := os.ReadFile("../../skills/cerne-authoring/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(skill), "An always-skipped test's mark proves nothing.") {
		t.Error("the skill does not say it")
	}
}
