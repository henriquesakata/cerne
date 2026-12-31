package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0816 crit. 15
func TestAboutQuestionRanksFirst(t *testing.T) {
	for _, q := range []string{
		"como faço uma nota aparecer só quando o card é sobre um assunto?",
		"how do I make a note show up only when the card is about a subject?",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "about:jira,atlassian") {
			t.Errorf("%q: rank 1 = %+v", q, got)
		}
	}
}
