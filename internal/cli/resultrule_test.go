package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0795 crit. 11
func TestResultDraftPromptTeachesWhatTheResultKeeps(t *testing.T) {
	for _, l := range doclang.Langs() {
		p := BuildResultDraftPrompt(l, store.Feature{ID: "F-0007"}, "spec", "plan", "", "")
		for _, want := range []string{"only what cannot be found in the code", "decisions the spec did not make",
			"Do not list files, functions or modules", "no marked test"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s prompt missing %q", l, want)
			}
		}
	}
}

// F-0795 crit. 11
func TestGuideAnswersWhatGoesInTheResult(t *testing.T) {
	for _, q := range []string{"what goes in the result", "what should I write in result.md"} {
		hits := guide.Search(guide.Corpus(Root()), q, 1)
		if len(hits) != 1 || !strings.Contains(hits[0].Text, "what the code does not tell") {
			t.Errorf("%q: first section = %+v", q, hits)
		}
	}
}

// F-0795 crit. 11: no help or prompt still asks a line of every criterion.
func TestNoHelpOrPromptAsksALineOfEveryCriterion(t *testing.T) {
	help, err := execCerne(t, "feature", "complete", "--help")
	if err != nil || !strings.Contains(help, "no marked test") || strings.Contains(help, "for each numbered spec criterion") {
		t.Errorf("complete --help: %v\n%s", err, help)
	}
	for _, l := range doclang.Langs() {
		p := BuildResultDraftPrompt(l, store.Feature{ID: "F-0007"}, "spec", "plan", "", "")
		for _, stale := range []string{"for every numbered criterion", "verify each numbered spec criterion"} {
			if strings.Contains(p, stale) {
				t.Errorf("%s prompt still says %q", l, stale)
			}
		}
	}
}
