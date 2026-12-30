package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0796 crit. 10: the guide answers what goes into a spec as the template does.
func TestGuideAnswersWhatGoesIntoASpec(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"what goes in a spec", "o que escrever na spec", "what should I write in spec.md"} {
		text := firstWhole(t, corpus, q, "What goes in a spec?")
		for _, want := range []string{
			"would the agent find this by reading the code, and would it go looking for it",
			"`N/A`", "Where else it shows", "Onde mais aparece", "not one test per criterion", "one line: model capability and effort",
		} {
			if text != "" && !strings.Contains(text, want) {
				t.Errorf("%q: the answer lacks %q:\n%s", q, want, text)
			}
		}
	}
}
