package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// F-0811 crit. 15: the question about a card that waits brings the entry of the
// mark first, with the three examples.
func TestGuideAnswersHowACardWaits(t *testing.T) {
	for _, q := range []string{"como deixo um card esperando uma data ou condição?", "how do I make a card wait for a date or a condition?"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Fatalf("no section for %q", q)
		}
		for _, want := range []string{"--hold on", "--reason", "--until", "wait for a date", "more testing", "real users", "--on-behalf"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: first section (%s) lacks %q:\n%s", q, got[0].Title, want, got[0].Text)
			}
		}
	}
}

// F-0811 crit. 11, 15: where a marked card shows has its own entry.
func TestGuideAnswersWhereMarkedCardsShow(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "why did a card on hold leave cerne next and what does hold date passed mean?", 1)
	if len(got) != 1 {
		t.Fatal("no section")
	}
	for _, want := range []string{"ON HOLD", "hold date passed", "HO-", "cerne feature list --hold"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("first section (%s) lacks %q", got[0].Title, want)
		}
	}
}

// F-0827 crit. 6: the question about the dot of a queue brings the entry that
// tells the queue from the other waits, and how to mark a card that waits.
func TestGuideAnswersTheDotOfAQueue(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "card aprovado com bolinha e uma passagem HO-: quem está nele?", 1)
	if len(got) != 1 {
		t.Fatal("no section")
	}
	for _, want := range []string{"Nobody is on it", "two or more open cards", "shows the dot", "Every other case shows a clock", `cerne feature set <id> --hold on --reason "<why>"`} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("first section (%s) lacks %q:\n%s", got[0].Title, want, got[0].Text)
		}
	}
}
