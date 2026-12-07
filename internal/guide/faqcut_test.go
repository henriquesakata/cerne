package guide

import (
	"testing"
	"unicode/utf8"
)

// F-0583 crit. 3: the guide cuts every section at maxText; a FAQ entry longer
// than that never reaches the agent whole, so no entry may pass it.
func TestFAQEntriesFitTheCut(t *testing.T) {
	for _, s := range faqSections(faq) {
		if n := utf8.RuneCountInString(s.Text); n > maxText {
			t.Errorf("FAQ entry %q has %d characters; the guide prints %d: split it by question or trim the repetition", s.Title, n, maxText)
		}
	}
}
