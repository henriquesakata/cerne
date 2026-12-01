package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// TestGuideAnswersSuperpowersSkills: asking about the Superpowers skills
// lands on the FAQ entry, and the text the guide returns (already cut) still
// carries the install, the opt-out and what each skill does.
func TestGuideAnswersSuperpowersSkills(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"superpowers skills", "how do I install cerne-brainstorming and cerne-writing-plans?"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "Superpowers") {
			t.Fatalf("%q: first result is %q (%s)", q, first.Title, first.Source)
		}
		for _, want := range []string{
			"`cerne skill install --superpowers`",
			"`cerne skill install --superpowers=false`",
			"`.cernerc`",
			"`superpowers:brainstorming`",
			"`superpowers:writing-plans`",
			"`cerne idea new`",
			"`plan.md`",
			"`--origin agent`",
		} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q:\n%s", q, want, first.Text)
			}
		}
	}
}
