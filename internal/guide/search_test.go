package guide

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func titles(secs []Section) string {
	var t []string
	for _, s := range secs {
		t = append(t, s.Title)
	}
	return strings.Join(t, "|")
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchFoldsAccentAndCase(t *testing.T) {
	secs := []Section{{Title: "Configuração", Source: "faq", Text: "muda o valor"}, {Title: "Outra", Source: "faq", Text: "nada"}}
	if got := titles(Search(secs, "CONFIGURACAO", 3)); got != "Configuração" {
		t.Fatalf("got %q", got)
	}
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchCoverageBeatsBM25(t *testing.T) {
	secs := []Section{
		{Title: "many", Source: "faq", Text: strings.Repeat("settings ", 30)},
		{Title: "both", Source: "faq", Text: "settings scope"},
	}
	if got := titles(Search(secs, "settings scope", 3)); got != "both|many" {
		t.Fatalf("got %q, want both|many", got)
	}
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchTitleTermsCount(t *testing.T) {
	secs := []Section{
		{Title: "body", Source: "faq", Text: "handoff agent"},
		{Title: "handoff agent", Source: "faq", Text: "x"},
	}
	if got := titles(Search(secs, "handoff agent", 3)); got != "handoff agent|body" {
		t.Fatalf("got %q", got)
	}
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchLimitCutAndEmpty(t *testing.T) {
	long := strings.Repeat("é", 2000) + " widget"
	secs := []Section{{Title: "a", Source: "faq", Text: "widget " + long}, {Title: "b", Source: "faq", Text: "widget"}, {Title: "c", Source: "faq", Text: "widget"}}
	got := Search(secs, "widget", 2)
	if len(got) != 2 {
		t.Fatalf("limit: %d sections", len(got))
	}
	for _, s := range got {
		if n := utf8.RuneCountInString(s.Text); n > 1200 {
			t.Errorf("%s: %d runes", s.Title, n)
		}
	}
	if !strings.HasSuffix(got[0].Text, "…") && !strings.HasSuffix(got[1].Text, "…") {
		t.Errorf("cut text lacks the ellipsis")
	}
	if len(Search(secs, "zzzz", 3)) != 0 || len(Search(secs, "  ", 3)) != 0 {
		t.Errorf("no match / blank query must return nothing")
	}
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchShortQueryFallsBack(t *testing.T) {
	secs := []Section{{Title: "UI", Source: "faq", Text: "api of the ui"}}
	if got := titles(Search(secs, "ui", 3)); got != "UI" {
		t.Fatalf("got %q", got)
	}
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchStopwordOnlyQueryMatchesNothing(t *testing.T) {
	secs := []Section{{Title: "The And", Source: "faq", Text: "the and a b"}}
	for _, q := range []string{"the", "AND", `a "b`, "to the"} {
		if got := Search(secs, q, 3); len(got) != 0 {
			t.Errorf("Search(%q) = %v, want nothing", q, titles(got))
		}
	}
	if got := titles(Search(secs, "ui", 3)); got != "" {
		t.Errorf("ui is not in this corpus: %q", got)
	}
}

// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestSearchTieBreaksFAQThenSkillThenHelp(t *testing.T) {
	secs := []Section{
		{Title: "cerne settings", Source: "help: cerne settings", Text: strings.Repeat("settings ", 20)},
		{Title: "Settings", Source: "skill: Settings", Text: strings.Repeat("settings ", 10)},
		{Title: "How to settings", Source: "faq", Text: "settings"},
	}
	// "settings" covers one term in each; titles hold it in all three.
	if got := titles(Search(secs, "settings", 3)); got != "How to settings|Settings|cerne settings" {
		t.Fatalf("got %q", got)
	}
}

// TestNamedCommandHelpTakesTheLastSlotOnlyBeyondOne: asking for a command by
// name brings its help into the limit (F-0399), but with --limit 1 the single
// best hit is never replaced.
// F-0584 crit. 7: unchanged assertion, green under the rarity ranking.
func TestNamedCommandHelpTakesTheLastSlotOnlyBeyondOne(t *testing.T) {
	secs := []Section{
		{Title: "Show everything", Source: "faq", Text: strings.Repeat("show ", 30)},
		{Title: "Showing it", Source: "faq", Text: strings.Repeat("show ", 20)},
		{Title: "Show off", Source: "skill: Show off", Text: strings.Repeat("show ", 10)},
		{Title: "cerne show", Source: "help: cerne show", Text: "show"},
	}
	if got := titles(Search(secs, "show", 1)); strings.Contains(got, "cerne show") {
		t.Errorf("limit 1 replaced the best hit: %q", got)
	}
	if got := titles(Search(secs, "show", 2)); !strings.Contains(got, "cerne show") {
		t.Errorf("limit 2 lost the named command: %q", got)
	}
}

// filler returns n distinct words that match no query term of these tests.
func filler(tag string, n int) string {
	w := make([]string, n)
	for i := range w {
		w[i] = fmt.Sprintf("%s%c%c", tag, 'a'+rune(i/26%26), 'a'+rune(i%26))
	}
	return strings.Join(w, " ")
}

// F-0584 crit. 1: a term few sections have outweighs terms most sections have,
// even when the section with the common terms covers more of the question.
func TestSearchRarityBeatsCommonCoverage(t *testing.T) {
	var secs []Section
	for i := 0; i < 8; i++ {
		secs = append(secs, Section{Title: fmt.Sprintf("common %d", i), Source: "faq", Text: "alpha beta " + filler("c", 4)})
	}
	secs = append(secs,
		Section{Title: "rare", Source: "faq", Text: "zeta " + filler("r", 5)},
		Section{Title: "other", Source: "faq", Text: filler("o", 6)},
	)
	if got := Search(secs, "alpha beta zeta", 3); len(got) == 0 || got[0].Title != "rare" {
		t.Fatalf("got %q, want rare first", titles(got))
	}
}

// F-0584 crit. 2: a section many times longer than the average does not win
// over a short one with the same rare terms just because its length also
// covers common terms (the "Feature loop" case of the F-0534 question).
func TestSearchLongSectionLosesToFocusedShort(t *testing.T) {
	var secs []Section
	for i := 0; i < 8; i++ {
		secs = append(secs, Section{Title: fmt.Sprintf("s%d", i), Source: "faq", Text: "its features " + filler(fmt.Sprintf("f%d", i), 10)})
	}
	secs = append(secs,
		Section{Title: "focused", Source: "faq", Text: "parent child " + filler("p", 18)},
		Section{Title: "long", Source: "reference: lifecycle.md", Text: "parent child its features " + filler("l", 600)},
	)
	if got := Search(secs, "parent child its features", 3); len(got) == 0 || got[0].Title != "focused" {
		t.Fatalf("got %q, want focused first", titles(got))
	}
}

// F-0584 crit. 3: a short section holding a single rare term of the question,
// even in its title, does not beat the one holding that term and the other
// rare terms (the bias N-0105 recorded for a plain bm25). With parent and child
// in three of the ten sections and covered in two, ordering by bm25 alone puts
// the short section first, so this fails on a ranking that falls back to it.
func TestSearchShortSingleTermLosesToFullCoverage(t *testing.T) {
	var secs []Section
	for i := 0; i < 8; i++ {
		text := filler(fmt.Sprintf("f%d", i), 20)
		if i < 2 {
			text = "parent child " + text
		}
		secs = append(secs, Section{Title: fmt.Sprintf("s%d", i), Source: "faq", Text: text})
	}
	secs = append(secs,
		Section{Title: "Is it covered?", Source: "faq", Text: "someone already"},
		Section{Title: "epic criterion", Source: "faq", Text: "covered parent child " + filler("e", 25)},
	)
	if got := Search(secs, "covered parent child", 3); len(got) == 0 || got[0].Title != "epic criterion" {
		t.Fatalf("got %q, want epic criterion first", titles(got))
	}
}

// Two forms of one word in the question ("tests", "testing") are one idea:
// counted once, they do not outweigh a rarer term, and the form kept is the
// one whose query also matches the other forms ("test" alone would match only
// itself). Found by the Gauntlet critic of the rarity ranking.
func TestSearchCountsAStemOnce(t *testing.T) {
	var secs []Section
	for i := 0; i < 8; i++ {
		secs = append(secs, Section{Title: fmt.Sprintf("s%d", i), Source: "faq", Text: filler(fmt.Sprintf("f%d", i), 20)})
	}
	secs[0].Text = "testing " + secs[0].Text
	secs = append(secs,
		Section{Title: "suite", Source: "faq", Text: "tests testing " + filler("t", 20)},
		Section{Title: "rare", Source: "faq", Text: "kilo " + filler("k", 20)},
	)
	if got := Search(secs, "tests testing kilo", 3); len(got) == 0 || got[0].Title != "rare" {
		t.Errorf("tests testing kilo: got %q, want rare first", titles(got))
	}
	if got := Search(secs, "test tests", 3); len(got) == 0 || got[0].Title != "suite" {
		t.Errorf("test tests: got %q, want suite first", titles(got))
	}
}

// F-0584 crit. 4: past the per-term query cap, the terms dropped are the most
// frequent in the corpus, never the last ones of the question.
func TestSearchKeepsRarestTerms(t *testing.T) {
	common := "alpha bravo charlie delta echo foxtrot golf hotel india"
	var secs []Section
	for i := 0; i < 9; i++ {
		secs = append(secs, Section{Title: fmt.Sprintf("s%d", i), Source: "faq", Text: common + " " + filler(fmt.Sprintf("f%d", i), 3)})
	}
	secs = append(secs, Section{Title: "kilo", Source: "faq", Text: "kilo " + filler("k", 11)})
	if got := Search(secs, common+" kilo", 3); len(got) == 0 || got[0].Title != "kilo" {
		t.Fatalf("got %q, want kilo first", titles(got))
	}
}
