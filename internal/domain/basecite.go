package domain

import (
	"regexp"
	"strings"
)

// A document of the project may cite an id of a linked base (F-0766):
// plat:N-0136 is never this project's N-0136, linked or not. This is the one
// reader of those citations in prose; an id expression that runs on free text
// runs on WithoutBaseIDs of it.

// ReservedBaseName reports a word that already means something before a colon
// (wiki:lessons/x), so it never names a base.
func ReservedBaseName(name string) bool { return name == "wiki" || name == "cerne" }

// BaseCitation is an id of a linked base cited in a text, at [Start, End).
type BaseCitation struct {
	Base, ID   string
	Start, End int
}

// BaseCitations are the ids of a linked base in text, in order. A name glued to
// more of a word (the "er" of Ver:) or a reserved one is no base name.
func BaseCitations(text string) []BaseCitation {
	var out []BaseCitation
	for _, m := range textIDRe.FindAllStringIndex(text, -1) {
		start, end := m[0], m[1]
		for {
			name, _, chained := strings.Cut(text[start:end], ":")
			if !chained {
				break
			}
			at := underscoresBefore(text, start)
			if at > 0 && (isIDByte(text[at-1]) || text[at-1] == '-') || ReservedBaseName(name) {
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
