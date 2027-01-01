package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The guide, the skill and the help of cerne dream tell noise at a note's
// moment from noise before it, and "why did a note stop appearing?" finds the
// explanation first.
//
// F-0825 crit. 8
func TestGuideTellsNoiseBeforeTheMoment(t *testing.T) {
	for _, q := range []string{"why did a note stop appearing?", "por que uma nota parou de aparecer?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Why did this note reach the agent") || !strings.Contains(got[0].Text, "called it noise there") {
			t.Errorf("%s: rank 1 = %+v", q, got)
		}
	}
	for _, q := range []string{"several cards said a note was noise, should it be retired?", "why did a note with a trigger not come in the package?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "its moment") && !strings.Contains(got[0].Text, "that moment") {
			t.Errorf("%s: rank 1 = %+v", q, got)
		}
	}
	dream, _, err := cli.Root().Find([]string{"dream"})
	if err != nil {
		t.Fatal(err)
	}
	skill, err := os.ReadFile("../../skills/cerne-authoring/reference/notes-and-knowledge.md")
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"cerne dream --help": dream.Long, "the skill": string(skill)} {
		if !strings.Contains(text, "at its moment") && !strings.Contains(text, "at their moment") || !strings.Contains(strings.ToLower(text), "before") {
			t.Errorf("%s does not tell the two apart", name)
		}
	}
}
