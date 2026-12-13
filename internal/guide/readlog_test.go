package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0602 crit. 9: the question the owner would ask finds the entry that
// explains the Found, but did not help list, first.
func TestGuideExplainsUnreadSearches(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "quais buscas acharam algo que o agente não leu", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "readlog.ndjson") || !strings.Contains(got[0].Text, "cerne note gist") {
		t.Fatalf("rank 1 = %+v, want the read log entry", got)
	}
}
