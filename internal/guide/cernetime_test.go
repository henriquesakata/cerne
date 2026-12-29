package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0781 crit. 9: the guide and the help of cerne cost say where the time and
// the size of each command are.
func TestCerneTimeQuestionRanksFirst(t *testing.T) {
	for _, q := range []string{"how long did cerne commands take on a card", "quanto tempo os comandos do cerne demoraram num card"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "by_command") || !strings.Contains(got[0].Text, "cerne cost") {
			t.Fatalf("%q: rank 1 = %+v", q, got)
		}
	}
	cmd, _, err := cli.Root().Find([]string{"cost"})
	if err != nil || !strings.Contains(cmd.Long, "cerne.by_command") {
		t.Fatalf("cerne cost --help = %v, %q", err, cmd.Long)
	}
}
