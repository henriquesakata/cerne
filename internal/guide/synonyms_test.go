package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0603 crit. 8: the question the owner would ask finds the entry that
// explains the glossary swap of the search and the synonym pairs first.
func TestGuideExplainsSearchSynonyms(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "como faço a busca achar a nota por outra palavra", 1)
	if len(got) != 1 || got[0].Source != "faq" || !strings.Contains(got[0].Text, "Also searched with") || !strings.Contains(got[0].Text, "synonym") {
		t.Fatalf("rank 1 = %+v, want the FAQ entry on search synonyms", got)
	}
}
