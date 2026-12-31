package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0708 crit. 24: asking how to see whether the project is getting better
// finds the Dashboard entry first, and the rework entry says where rework is.
func TestGuideExplainsTheDashboard(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{
		"como vejo rápido se o projeto está melhorando ou piorando",
		"how do I see at a glance whether the project is getting better or worse",
	} {
		got := guide.Search(corpus, q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Text, "compared with the period before") {
			t.Fatalf("%q: rank 1 = %+v, want the Dashboard entry", q, got)
		}
		// T-0023 crit. 4: the heatmap comes right below the gates
		for _, want := range []string{"below it the heatmap; then five numbers", "#/?days=", "knowledge", "cerne decision new"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: the Dashboard entry does not say %q", q, want)
			}
		}
	}
	// F-0817 crit. 20
	got := guide.Search(corpus, "what does the Dashboard show", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I see at a glance") || !strings.Contains(got[0].Text, "Every weekly chart has a sentence:") {
		t.Fatalf("what does the Dashboard show: rank 1 = %+v", got)
	}
	for _, want := range []string{"models and the costliest ones", "what is in progress"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("the Dashboard entry does not say %q", want)
		}
	}
	weekly := got[0].Text[strings.Index(got[0].Text, "Then weekly charts"):]
	if list, _, _ := strings.Cut(weekly, ". "); strings.Contains(strings.Split(list, ";")[0], "in progress") {
		t.Errorf("what is in progress is listed as a weekly chart: %q", list)
	}
	rework := guide.Search(corpus, "Where do I see the rework of a delivered card?", 1)
	if len(rework) != 1 || strings.Contains(rework[0].Text, "Health > Process") || !strings.Contains(rework[0].Text, "Features tab") {
		t.Fatalf("rework entry = %+v", rework)
	}
}
