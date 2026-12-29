package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0771 crit. 2: every way a document check says how to close the card.
func TestReminderWordsDropTheCloseInstructions(t *testing.T) {
	f := store.Feature{ID: "F-0001", Title: "x", State: domain.StateInDevelopment}
	edit := EditDoc(f, "result.md")
	words := reminderWords(f)
	for in, want := range map[string]string{
		"result document required — " + edit:                                                          "result document required",
		"sent back: \"r\" — record the adjustment in the result: " + edit:                             "sent back: \"r\" — record the adjustment in the result",
		"cite [[P-1]] in the result (" + edit + "), or unlink it":                                     "cite [[P-1]] in the result, or unlink it",
		"no evidence — feature in_development: " + lint.CloseResultFix(f.ID) + ". Form: x\n— " + edit: "no evidence. Form: x",
	} {
		if got := words.Replace(in); got != want || strings.Contains(got, "cerne feature complete") {
			t.Errorf("Replace(%q) = %q, want %q", in, got, want)
		}
	}
}
