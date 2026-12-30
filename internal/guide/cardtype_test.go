package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// F-0804 crit. 7, 8, 9: the guide answers which card to open with the ordered
// table and the four tie-breakers, in English and in Portuguese.
func TestGuideSaysWhichCardToOpen(t *testing.T) {
	corpus := Corpus(&cobra.Command{Use: "cerne"})
	for _, q := range []string{
		"should I open a feature, a task or a bug?", "when do I use a task?", "when do I use an epic?",
		"abro feature, task ou bug?", "quando uso uma task?", "quando uso um épico?",
	} {
		got := Search(corpus, q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Should I open a feature, a task or a bug?") {
			t.Errorf("%q: rank 1 is %+v", q, got)
		}
	}
	text := Search(corpus, "abro feature, task ou bug?", 1)[0].Text
	rows := []string{"| Bug (`B-`) |", "| Task (`T-`) |", "| Epic (`E-`), with one task per step |", "| Feature (`F-`) |", "| Work (`W-`) |",
		"it is a feature, not a bug", "it is a feature with `--parent`", "even without changing the product", "There is no loose task"}
	at := 0
	for _, want := range rows {
		i := strings.Index(text[at:], want)
		if i < 0 {
			t.Fatalf("answer lacks %q, or has it out of order:\n%s", want, text)
		}
		at += i
	}
}
