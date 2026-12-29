package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0793 crit. 4: why the Lint page and the command differ is answered first.
func TestGuideExplainsTheLintPage(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"why do the Lint page and cerne lint show different numbers",
		"por que a página Lint e o cerne lint mostram números diferentes",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" {
			t.Fatalf("%q: first entry = %+v", q, got)
		}
		for _, want := range []string{"cerne next", "cerne push --dry-run", "read the project's code", "one minute", "cerne serve", "cannot be read"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: the answer lacks %q:\n%s", q, want, got[0].Text)
			}
		}
	}
}
