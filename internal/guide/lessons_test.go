package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0752 crit. 1, 9
func TestGuideExplainsTheLessonsPage(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"what tends to go wrong with this component",
		"o que costuma dar errado num componente",
		"how do I write the lessons page of a component",
		"quando refazer a página de lições",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "cerne dream --lessons") || !strings.Contains(got[0].Text, "cerne show wiki:lessons/") {
			t.Errorf("%q: first entry = %+v", q, got)
		}
	}
}
