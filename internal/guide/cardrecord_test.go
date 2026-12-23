package guide_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0721 crit. 13: the guide answers at rank 1 with the command, the key and
// what the record does not prove.
func TestCardRecordEntryRanksFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I see which knowledge the delivered cards used?", 1)
	if len(got) != 1 || got[0].Source != "faq" || utf8.RuneCountInString(got[0].Text) > 1200 {
		t.Fatalf("rank 1 = %+v", got)
	}
	for _, want := range []string{"cerne stats --knowledge", "usage.card_record", "does not prove", "a card with children is an epic"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("entry lacks %q: %s", want, got[0].Text)
		}
	}
}
