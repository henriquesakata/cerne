package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0732 crit. 8
func TestGuideExplainsHowANoteChangesPlace(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "a nota aparece onde não serve, como corrigir?", 1)
	if len(got) != 1 {
		t.Fatal("no answer")
	}
	for _, w := range []string{"cerne dream --notes", "`trigger`", "cerne dream accept", "cerne note when"} {
		if !strings.Contains(got[0].Text, w) {
			t.Fatalf("rank 1 lacks %q: %.300s", w, got[0].Title+" "+got[0].Text)
		}
	}
}
