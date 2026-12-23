package guide_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0720 crit. 14: the guide answers both questions at rank 1, whole.
func TestSearchStepsEntries(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for q, want := range map[string]string{
		"how do I get more detail from cerne search?":       "--details",
		"how do I read the experience of a delivered card?": "--doc experience",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, want) || utf8.RuneCountInString(got[0].Text) > 1200 {
			t.Errorf("%q: rank 1 = %+v, want the faq entry with %q within 1200 characters", q, got, want)
		}
	}
}
