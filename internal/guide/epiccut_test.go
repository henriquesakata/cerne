package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// F-0819 crit. 16: the entry comes first, whole, in either language, and says
// the table, the score and how to bring a note.
func TestGuideAnswersWhyANoteReachedTheAgent(t *testing.T) {
	for _, q := range []string{
		"why did this note reach the agent?",
		"why did this note not reach the agent?",
		"por que esta nota chegou ao agente?",
		"por que esta nota não chegou ao agente?",
		"why did a note not appear in the package?",
		"why did a note stop being suggested on the next card of the epic?",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did this note reach the agent, or not") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("entry has %d characters, the guide prints 1200", n)
		}
		for _, want := range []string{"held", "3.5", "two cards called it noise", "convention", "Left out", "left_out", "[[N-NNNN]]", "cerne note feedback", "--helped"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}

// F-0819 crit. 16: no answer still tells one of the filters that left.
func TestGuideTellsNoFilterThatLeft(t *testing.T) {
	for _, e := range Corpus(&cobra.Command{Use: "cerne"}) {
		for _, old := range []string{"next cards of the epic, or of those", "unless it helped a card there", "only counts the other three"} {
			if strings.Contains(e.Text, old) {
				t.Errorf("%q still says %q", e.Title, old)
			}
		}
	}
}

// F-0819 crit. 16: the questions about a note's score and how it did come to the
// entry that says where each is read.
func TestGuideAnswersWhereTheScoreIsRead(t *testing.T) {
	for _, q := range []string{
		"what is the score of a note?",
		"does the note score predict what helps?",
		"which rules are called noise and never helped?",
		"qual é a pontuação de uma nota?",
		"quais regras foram chamadas de ruído e nunca ajudaram?",
	} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "What is a note's score") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
			t.Errorf("entry has %d characters, the guide prints 1200", n)
		}
		for _, want := range []string{"cerne note show", "cerne stats --knowledge", "score_bands", "noisy_rules", "cerne note when", "not measured"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}
