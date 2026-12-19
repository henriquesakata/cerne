package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0663 crit. 11: the two questions an agent asks land on their entries, and
// the text the guide prints carries the command.
func TestGuideAnswersLearnedSkills(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for q, want := range map[string]string{
		"como faço uma nota virar skill do agente?": "cerne skill promote",
		"como desligo as skills aprendidas?":        "skills.learned",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, want) {
			t.Errorf("%q: rank 1 = %+v, want a faq entry with %q", q, got, want)
		}
	}
}
