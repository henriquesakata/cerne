package domain

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// A document of the project may cite an id of a linked base (F-0766):
// plat:N-0136 is never this project's N-0136, linked or not. This is the one
// reader of those citations in prose; an id expression that runs on free text
// runs on WithoutBaseIDs of it.

// ReservedBaseName reports a word that already means something before a colon,
// so it never names a base. ui/src/baseIds.ts has the same list.
func ReservedBaseName(name string) bool { return slices.Contains(reservedBaseNames, name) }

var reservedBaseNames = []string{
	"card",    // the source of a delivered card in a dream pass (card:F-0012)
	"cerne",   // cerne's own links (cerne:N-0001)
	"link",    // found before an id in the data of existing projects
	"tighten", // the id of a risk proposal (tighten:F-0012)
	"wiki",    // wiki links (wiki:lessons/x)
}

// BaseCitation is an id of a linked base cited in a text, at [Start, End).
type BaseCitation struct {
	Base, ID   string
	Start, End int
}

// BaseCitations are the ids of a linked base in text, in order. A name glued to
// more of a word (the "er" of Ver:, the "o" of Decisão:) or a reserved one is no
// base name.
func BaseCitations(text string) []BaseCitation {
	var out []BaseCitation
	for _, m := range chainedIDs(text) {
		start, end := m[0]+escapeLen(text, m[0], m[1]), m[1]
		for {
			name, _, chained := strings.Cut(text[start:end], ":")
			if !chained {
				break
			}
			if name == "" || name[0] < 'a' || name[0] > 'z' || glued(text, start) || ReservedBaseName(name) {
				start += len(name) + 1
				continue
			}
			base, id, _ := SplitQualifiedID(text[start:end])
			out = append(out, BaseCitation{base, id, start, end})
			break
		}
	}
	return out
}

// chainedIDs is where textIDRe matches in the words of text that hold ":" before
// the letters, "-" and a digit of an id. textIDRe starts with no literal and
// costs too much to run over every document of a lint.
func chainedIDs(text string) (out [][2]int) {
	done := 0 // words read up to here
	for from := 0; ; {
		at := strings.IndexByte(text[from:], ':')
		if at < 0 {
			return out
		}
		at += from
		from = at + 1
		n := from
		for n < len(text) && isASCIILetter(text[n]) {
			n++
		}
		if n == from || n+1 >= len(text) || text[n] != '-' || text[n+1] < '0' || text[n+1] > '9' {
			continue
		}
		lo, hi := at, n
		for lo > done && isIDWordByte(text[lo-1]) {
			lo--
		}
		for hi < len(text) && isIDWordByte(text[hi]) {
			hi++
		}
		for _, m := range textIDRe.FindAllStringIndex(text[lo:hi], -1) {
			out = append(out, [2]int{lo + m[0], lo + m[1]})
		}
		done, from = hi, hi
	}
}

func isASCIILetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// isIDWordByte reports a byte textIDRe can match.
func isIDWordByte(c byte) bool {
	return isASCIILetter(c) || c >= '0' && c <= '9' || c == '-' || c == ':'
}

// escapeLen is the length of what, in the first name of text[start:end], is the
// tail of an escape of encoded JSON: the "n" of "\nplat:N-0001".
func escapeLen(text string, start, end int) int {
	if start == 0 || text[start-1] != '\\' || !strings.Contains(text[start:end], ":") {
		return 0
	}
	return len(escapeTailRe.FindString(text[start:end]))
}

// glued reports whether what starts at at is the end of a longer word, italics
// aside: a letter, a mark (a decomposed accent), a digit or "-" comes before.
func glued(text string, at int) bool {
	at = underscoresBefore(text, at)
	if jsonEscapeRe.MatchString(text[max(0, at-6):at]) {
		return false
	}
	r, size := utf8.DecodeLastRuneInString(text[:at])
	return size > 0 && (isWordRune(r) || r == '-')
}

// notAnID replaces the bytes of a base id: no word, no space and no markdown.
const notAnID = "\x1a"

// WithoutBaseIDs is text with every id of a linked base blanked, byte for byte:
// an id expression run on it finds only this project's ids, at offsets that
// still hold for text.
func WithoutBaseIDs(text string) string {
	cited := BaseCitations(text)
	if len(cited) == 0 {
		return text
	}
	out := []byte(text)
	for _, c := range cited {
		copy(out[c.Start:c.End], strings.Repeat(notAnID, c.End-c.Start))
	}
	return string(out)
}

// ReplaceLocalIDs is rx.ReplaceAllStringFunc over this project's ids alone.
func ReplaceLocalIDs(rx *regexp.Regexp, text string, repl func(string) string) string {
	var b strings.Builder
	done := 0
	for _, m := range rx.FindAllStringIndex(WithoutBaseIDs(text), -1) {
		b.WriteString(text[done:m[0]])
		b.WriteString(repl(text[m[0]:m[1]]))
		done = m[1]
	}
	b.WriteString(text[done:])
	return b.String()
}

// LocalIDs are this project's entity ids in the prose of text, in order, each
// once: not an id of a base, nor one inside an address or a path.
func LocalIDs(text string) []string {
	blank := WithoutBaseIDs(text)
	var out []string
	for _, at := range idsToQualify(blank) {
		if id := strings.ToUpper(blank[at[0]:at[1]]); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
