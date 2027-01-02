package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0828 crit. 14: asking about the model of ask lands on the entry that names
// ask.model; the help says the default mode.
func TestGuideAnswersAskModel(t *testing.T) {
	root := cli.Root()
	corpus := guide.Corpus(root)
	for _, q := range []string{
		"escolher o modelo do ask",
		"choose the model of ask",
		"cheaper model only for cerne ask",
		"which model answered ask and how many tokens did it spend",
	} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "`ask.model`") {
			t.Fatalf("%q: first result %+v lacks ask.model", q, got)
		}
	}
	ask, _, err := root.Find([]string{"ask"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"subscription CLI found", "delegation when there is none"} {
		if !strings.Contains(ask.Long, want) {
			t.Errorf("ask help lacks %q:\n%s", want, ask.Long)
		}
	}
	if strings.Contains(ask.Long, "delegation mode (default)") {
		t.Errorf("ask help still calls delegation the default:\n%s", ask.Long)
	}
}
