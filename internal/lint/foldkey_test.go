package lint

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// wordClass is a word rune: a letter, a decimal digit, '_' or a combining mark.
const wordClass = `\p{L}\p{Nd}_\p{Mn}\p{Mc}`

var wordRune = regexp.MustCompile(`^[` + wordClass + `]$`)

// wordOracle is the whole-word boundary as a plain regexp, independent of
// wordMatcher: a literal edge that is a word rune needs the text's end or a
// non-word rune beside it; any other edge needs nothing. It only answers
// whether the literal occurs, which is all MatchString needs (B-0101).
func wordOracle(lit string) *regexp.Regexp {
	pre, post := "", ""
	if first, _ := utf8.DecodeRuneInString(lit); lit != "" && wordRune.MatchString(string(first)) {
		pre = `(?:^|[^` + wordClass + `])`
	}
	if last, _ := utf8.DecodeLastRuneInString(lit); lit != "" && wordRune.MatchString(string(last)) {
		post = `(?:$|[^` + wordClass + `])`
	}
	return regexp.MustCompile(`(?i)` + pre + regexp.QuoteMeta(lit) + post)
}

// TestWordFilterNeverHidesAMatch pins that the folded-literal filter is a
// necessary condition of the matcher: wherever the oracle finds the word, the
// filter lets it through (F-0404) and the matcher agrees (B-0101). Kelvin sign
// and long s fold to k and s; accented and non-word edges pin the boundary.
func TestWordFilterNeverHidesAMatch(t *testing.T) {
	lits := []string{"kelvin", "KELVIN", "Kelvin", "stock", "ſtock", "Café", "ÉTÉ", "F-0001", "ǅ", "Orchard Kelvin gauge", "Orchard Kelvin gauge", "",
		"área", "você", "C++", "Índice de busca"}
	texts := []string{
		"a kelvin b", "a KELVIN b", "a Kelvin b", "STOCK", "ſtock", "stock", "ſTOCK",
		"café", "CAFÉ", "été", "ÉTÉ", "f-0001", "x F-0001 y", "ǆ ǈ", "unrelated", "ORCHARD KELVIN GAUGE", "orchard kelvin gauge", "orchard Kelvin gauge", "Kelvin", "x",
		"a área b", "áreas", "subárea", "você.", "vocês", "e você, então", "C++ roda", "C++x", "aC++", "índice de busca é", "o Índice de buscas", "F-0001é", "àF-0001",
	}
	for _, l := range lits {
		w, oracle := newWord(l), wordOracle(l)
		for _, tx := range texts {
			want := oracle.MatchString(tx)
			if got := w.match(tx, foldKey(tx)); got != want {
				t.Errorf("lit %q text %q: match=%v, oracle=%v", l, tx, got, want)
			}
			if want && !strings.Contains(foldKey(tx), foldKey(l)) {
				t.Errorf("lit %q text %q: filter would hide a match", l, tx)
			}
		}
	}
}

// The gate itself: a matcher that WOULD match is not run when the folded
// literal is absent, and an empty literal falls through to the matcher.
func TestWordGateSkipsTheMatcher(t *testing.T) {
	w := word{rx: unicodeWordRx("abc"), lit: foldKey("zzz")}
	if !w.rx.MatchString("abc") {
		t.Fatal("fixture: the matcher must match")
	}
	if w.match("abc", foldKey("abc")) {
		t.Fatal("the folded literal is absent: the matcher must not run")
	}
	e := newWord("")
	for _, tx := range []string{"", "x y"} {
		if got, want := e.match(tx, foldKey(tx)), e.rx.MatchString(tx); got != want {
			t.Errorf("empty literal on %q: got %v, matcher %v", tx, got, want)
		}
	}
}
