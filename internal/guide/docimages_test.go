package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0760 crit. 13: the folder, the syntax and both ways in.
func TestGuideAnswersHowToAddAnImage(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"como colocar uma imagem num documento",
		"how do I add an image to a document?",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" {
			t.Fatalf("%q: no faq result: %+v", q, got)
		}
		for _, want := range []string{"content/assets/", ".docs/current/assets/", "![", "../../assets/", "cerne ui", "cerne push"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: rank 1 %q lacks %q", q, got[0].Title, want)
			}
		}
	}
}
