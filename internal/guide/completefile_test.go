package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0770 crit. 7: the guide and the skill teach --file as the way to close.
func TestCloseIsTaughtWithFile(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I close a feature", 3)
	if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "cerne feature complete <F-id> --file <result.md>") {
		t.Errorf("first result does not teach --file: %+v", got)
	}
	for _, p := range []string{"SKILL.md", "reference/lifecycle.md"} {
		b, err := os.ReadFile("../../skills/cerne-authoring/" + p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "cerne feature complete F-NNNN --file <result.md>") {
			t.Errorf("%s does not teach --file", p)
		}
		if strings.Contains(string(b), "`cerne push`, then `cerne feature complete") {
			t.Errorf("%s still teaches push before complete", p)
		}
	}
}
