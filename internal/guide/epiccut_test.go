package guide

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// TestGuideAnswersWhyANoteStoppedInTheEpic (F-0717 crit. 8): the entry comes
// first, whole, and says how to bring the note back.
func TestGuideAnswersWhyANoteStoppedInTheEpic(t *testing.T) {
	// F-0717 crit. 8
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), "why did a note stop being suggested on the next card of the epic?", 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did a note stop being suggested") {
		t.Fatalf("rank 1 is not the entry: %+v", got)
	}
	if n := utf8.RuneCountInString(got[0].Text); n > 1200 {
		t.Errorf("entry has %d characters, the guide prints 1200", n)
	}
	for _, want := range []string{"cerne note feedback", "--helped", "cerne context", "[[N-NNNN]]", "Left out", "same context", "cited file or component", "a link has no such group", "30 days", "epic"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}

// TestGuideAnswersWhyANoteIsNotInThePackage (F-0743 crit. 10): the entry comes
// first, whole, in either language, and says why and how to see the note.
func TestGuideAnswersWhyANoteIsNotInThePackage(t *testing.T) {
	// F-0743 crit. 10
	for _, q := range []string{"why did a note not appear in the package?", "por que uma nota não apareceu no pacote?"} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did a note not appear in the package") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		for _, want := range []string{"Left out", "left_out", "--all", "noise", "linked", "30 days", "--budget"} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("answer lacks %q", want)
			}
		}
	}
}

// F-0792 crit. 10: asked about the line that counts the notes of the card's
// text, the guide answers with the package entry, the field and --all.
func TestGuideAnswersTheNotesThatOnlyShareWords(t *testing.T) {
	q := "why does the package say some notes only share words with the card"
	got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
	if len(got) == 0 || !strings.HasPrefix(got[0].Title, "Why did a note not appear in the package") {
		t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
	}
	for _, want := range []string{"only shares words", "counted, not listed", "`--all` lists up to five", "text_left_out"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("answer lacks %q", want)
		}
	}
}
