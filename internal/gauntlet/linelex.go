package gauntlet

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// lineText is a changed line read once, from left to right: whichever of a
// string, a block comment, a line comment or a regex literal opens first wins.
type lineText struct {
	bare     string // without the comments, where declarations are searched
	code     string // bare with each string emptied, where checks and skips are
	comments string // the comments, each with its opener, where silencers are
}

// syntax is what opens a comment or a string in a language.
type syntax struct {
	lineOpeners []string
	blocks      [][2]string
	regex       bool // has regex literals
	star        bool // a line opening with "* " continues a block comment
	prose       bool // unknown language: a quote after a letter is an apostrophe
}

var (
	cBlock   = [2]string{"/*", "*/"}
	goSyntax = syntax{lineOpeners: []string{"//"}, blocks: [][2]string{cBlock}, star: true}
	jsSyntax = syntax{lineOpeners: []string{"//"}, blocks: [][2]string{cBlock}, star: true, regex: true}
	pySyntax = syntax{lineOpeners: []string{"#"}}
	anyFile  = syntax{lineOpeners: []string{"//", "#"}, blocks: [][2]string{cBlock, {"<!--", "-->"}}, star: true, prose: true}
)

func syntaxOf(ext string) syntax {
	switch testLangs[ext] {
	case goTests:
		return goSyntax
	case jsTests:
		return jsSyntax
	case pyTests:
		return pySyntax
	}
	return anyFile
}

// readLine splits a line. When it is ambiguous, such as a quote that never
// closes, the text stays code, so that a signal shows rather than hides.
func readLine(ext, line string) lineText {
	s := syntaxOf(ext)
	var bare, code, comments strings.Builder
	i := 0
	if s.star {
		i = starComment(line)
		comments.WriteString(line[:i])
	}
	for i < len(line) {
		if n := s.comment(line[i:]); n > 0 {
			comments.WriteString(" " + line[i:i+n])
			i += n
			continue
		}
		if n := s.literal(line, i); n > 0 {
			bare.WriteString(line[i : i+n])
			code.WriteString(`""`)
			i += n
			continue
		}
		bare.WriteByte(line[i])
		code.WriteByte(line[i])
		i++
	}
	return lineText{bare.String(), code.String(), comments.String()}
}

// starComment is how much of a line opening with a star is the tail of a block
// comment. "*p = 1" is code.
var starRe = regexp.MustCompile(`^\s*\*(?:\s|/|$)`)

func starComment(line string) int {
	if !starRe.MatchString(line) {
		return 0
	}
	if end := strings.Index(line, "*/"); end >= 0 {
		return end + 2
	}
	return len(line)
}

// comment is the length of the comment s opens with.
func (x syntax) comment(s string) int {
	for _, o := range x.lineOpeners {
		if strings.HasPrefix(s, o) {
			return len(s)
		}
	}
	for _, b := range x.blocks {
		if rest, ok := strings.CutPrefix(s, b[0]); ok {
			if end := strings.Index(rest, b[1]); end >= 0 {
				return len(b[0]) + end + len(b[1])
			}
			return len(s)
		}
	}
	return 0
}

// literal is the length of the string or regex literal that opens at line[i].
func (x syntax) literal(line string, i int) int {
	switch q := line[i]; q {
	case '"', '\'', '`':
		if x.prose && i > 0 && (unicode.IsLetter(rune(line[i-1])) || unicode.IsDigit(rune(line[i-1]))) {
			return 0
		}
		return closing(line[i:], q, false)
	case '/':
		if x.regex && valueStarts(line[:i]) {
			n := closing(line[i:], '/', true)
			if n > 0 && (strings.HasPrefix(line[i+n:], "/") || strings.HasPrefix(line[i+n:], "*")) {
				return 0 // "/> //": the closing slash opens a comment
			}
			return n
		}
	}
	return 0
}

// closing is the length of s up to the quote that closes the one it opens
// with, escapes skipped and, in a regex, the classes; 0 when none does.
func closing(s string, quote byte, classes bool) int {
	inClass := false
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case classes && s[i] == '[':
			inClass = true
		case classes && s[i] == ']':
			inClass = false
		case s[i] == quote && !inClass:
			return i + 1
		}
	}
	return 0
}

var valueWords = []string{"return", "typeof", "case", "in", "of", "delete", "void", "instanceof", "new", "throw", "yield", "await"}

// valueStarts reports whether a value, and so a regex literal, can start after
// before. "<" and "}" are left out: they come before the slash of a JSX tag.
func valueStarts(before string) bool {
	t := strings.TrimRight(before, " \t")
	if t == "" || strings.HasSuffix(t, "=>") || strings.ContainsRune("(,=:[!&|?{;+-*%^~", rune(t[len(t)-1])) {
		return true
	}
	word := t[strings.LastIndexFunc(t, func(r rune) bool { return !unicode.IsLetter(r) })+1:]
	return slices.Contains(valueWords, word)
}
