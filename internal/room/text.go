package room

import (
	"strconv"
	"strings"
	"unicode"
)

// CleanText makes every kind of line break in s a "\n" and drops the other
// control characters, except the tab: what a participant wrote reaches a
// terminal and a document as plain lines (B-0207).
func CleanText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n', r == '\t':
			return r
		case strings.ContainsRune("\r\v\f\u0085\u2028\u2029", r):
			return '\n'
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n"))
}

// OneLine is CleanText for a field that fills one line, such as a topic or a
// bio: a line break becomes a space (B-0208).
func OneLine(s string) string {
	return strings.ReplaceAll(CleanText(s), "\n", " ")
}

// QuoteNick quotes a nick that could pass for the punctuation around it, for
// an event name or for another nick; an ordinary one is returned as it is
// (B-0207).
func QuoteNick(nick string) string {
	q := strconv.Quote(nick)
	if q != `"`+nick+`"` || strings.ContainsAny(nick, "[](),:—") || nick != strings.TrimSpace(nick) || nick == "open" || nick == "close" {
		return q
	}
	return nick
}
