package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0832 crit. 15: the board, the reading, and that the decision is still the
// person's, taken as today.
func TestGuideAnswersApprovingFromThePhone(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"aprovar pelo celular", "approve from my phone"} {
		text := firstWhole(t, corpus, q, "How do I approve from my phone")
		for _, want := range []string{"cerne status --person", "cerne status --person <id>", "delivery.forge",
			"cerne show <id> --doc spec", "`cards`, `quadro` or `board`", "hooks.prompt_notes",
			"still taken as today", "an agent never approves or accepts"} {
			if !strings.Contains(text, want) {
				t.Errorf("%q: lacks %q:\n%s", q, want, text)
			}
		}
	}
}
