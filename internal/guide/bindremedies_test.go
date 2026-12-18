package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0642 crit. 14: the binding questions of the audits, and the one about a
// refused repeat of `work start`, land on the entry that gives the real causes
// (a failed call binds; a lost output binds by the session) and the remedies
// (repeat the start alone to adopt, --from to take over), and does not blame a
// pipe or a chain by themselves.
func TestBindingQuestionsGetTheAdoptionAnswer(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"How do I know my session was really bound to the work item I started?",
		"Why does a hook say a work item was not bound even though the command output mentioned its id?",
		"How do I make sure my session is bound to the work item I just started?",
		"I ran cerne work start again and the duplicate guard refused it, but the W- is mine",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, "How do I make sure my session is linked (bound)") {
			t.Errorf("%q: rank 1 = %+v", q, got)
			continue
		}
		body := got[0].Text
		for _, want := range []string{"--from", "adopt"} {
			if !strings.Contains(body, want) {
				t.Errorf("%q: entry lacks %q:\n%s", q, want, body)
			}
		}
		if strings.Contains(body, "piped, redirected, chained") {
			t.Errorf("%q: entry still blames the shape of the command:\n%s", q, body)
		}
	}
}
