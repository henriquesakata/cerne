package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0806 crit. 14: the guide answers about the write queue, its failures and
// --wait with that entry first.
func TestGuideAnswersTheWriteQueue(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"why does work log say queued",
		"what does --wait do in work log",
		"was my work log saved to the backend",
		"what happens when a queued write fails",
		"cerne next lists a set aside write, how do I resolve it",
		"my note feedback is queued, when is it written",
		"learnings skip queued without network",
		"o que é a fila de escrita em segundo plano",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "cerne queue retry") || !strings.Contains(got[0].Text, "--wait") {
			title := ""
			if len(got) == 1 {
				title = strings.SplitN(got[0].Text, "\n", 2)[0]
			}
			t.Errorf("%q: first is %q", q, title)
		}
	}
}
