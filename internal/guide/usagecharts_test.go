package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0702 crit. 15: the question the owner asks finds the entry of the agents
// usage screen first.
func TestGuideExplainsUsageCharts(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "como vejo se os agentes estão errando menos", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "Error rate per day") {
		t.Fatalf("rank 1 = %+v, want the usage charts entry", got)
	}
}
