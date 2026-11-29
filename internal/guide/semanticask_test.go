package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0532 (N-0060): asking about semantic search lands on the FAQ entry that
// names the three settings, the model the person pulls and the fallback.
func TestGuideAnswersSemanticAsk(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"semantic search", "ask in another language", "ollama"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 {
			t.Fatalf("%q: no result", q)
		}
		first := got[0]
		if first.Source != "faq" || !strings.Contains(first.Title, "semantic search") {
			t.Fatalf("%q: first result is %q", q, first.Title)
		}
		for _, want := range []string{"`ask.semantic`", "`ask.embed_model`", "ollama pull", "keywords only"} {
			if !strings.Contains(first.Text, want) {
				t.Errorf("%q: entry lacks %q", q, want)
			}
		}
	}
}

// F-0533 crit. 7: asking how to fill the cache on a slow machine lands on the
// entry that names the command.
func TestGuideAnswersWarmCache(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, q := range []string{"warm the cache", "ask slow cpu", "compute every vector at once"} {
		got := guide.Search(corpus, q, 3)
		if len(got) == 0 || !strings.Contains(got[0].Text, "cerne ask --warm") {
			t.Fatalf("%q: first result %+v lacks cerne ask --warm", q, got)
		}
	}
}
