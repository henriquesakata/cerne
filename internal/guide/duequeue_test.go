package guide_test

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// The guide, the help of cerne dream, the skill and the changelog say that the
// short pass is the way of the notes without a condition.
//
// F-0820 crit. 11
func TestTeachesTheShortPassForNotesWithoutCondition(t *testing.T) {
	want := []string{"cerne dream --notes --due", "about", "retire, merge or shorten", "again"}
	for _, q := range []string{
		"many notes have no condition",
		"most of my active notes have no condition, what do I do?",
		"how do I add a condition to hundreds of notes at once?",
		"lint says 519 of 601 active notes have no condition",
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("%s: nothing found", q)
		}
		for _, w := range want {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%s: rank 1 %q lacks %q", q, got[0].Title, w)
			}
		}
	}
	which := guide.Search(guide.Corpus(cli.Root()), "which condition do I give a note?", 1)
	if len(which) != 1 || !strings.Contains(which[0].Text, "cerne dream --notes --due") || !strings.Contains(which[0].Text, "until none is left") {
		t.Errorf("which condition: %+v", which)
	}
	dream, _, err := cli.Root().Find([]string{"dream"})
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"cerne dream --help": dream.Long}
	for name, path := range map[string]string{"the skill": "../../skills/cerne-authoring/reference/notes-and-knowledge.md", "the changelog": "../../CHANGELOG.md"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		texts[name] = string(b)
		if name == "the changelog" {
			texts[name], _, _ = strings.Cut(texts[name], "\n## [0.")
		}
	}
	for name, text := range texts {
		for _, w := range []string{"notes with no condition", "until none is left", "about:"} {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
}
