package gauntlet

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrMaskLine refuses a mask file with a line that is not a "from==>to" pair,
// or with no pair at all.
var ErrMaskLine = errors.New("bad mask line")

// sideMark finds "lado A", "Side-B", "lado_A": the label of a side.
var sideMark = regexp.MustCompile(`(?i:lado|side)[ _-][AB]`)

// Mask is the TL's list of literal replacements plus the terms that must not
// survive them.
type Mask struct {
	pairs [][2]string
	scans []*regexp.Regexp
}

// ParseMask reads "from==>to" lines (blank lines skipped, no comments);
// project joins the terms Scan looks for.
func ParseMask(b []byte, project string) (*Mask, error) {
	m := &Mask{}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	for i, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSuffix(l, "\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		from, to, ok := strings.Cut(l, "==>")
		if !ok || from == "" {
			return nil, fmt.Errorf("line %d: want from==>to with a non-empty from: %w", i+1, ErrMaskLine)
		}
		m.pairs = append(m.pairs, [2]string{from, to})
		m.scans = append(m.scans, regexp.MustCompile("(?i)"+regexp.QuoteMeta(from)))
	}
	if len(m.pairs) == 0 {
		return nil, fmt.Errorf("no pair in the file: %w", ErrMaskLine)
	}
	if project != "" {
		m.scans = append(m.scans, regexp.MustCompile("(?i)"+regexp.QuoteMeta(project)))
	}
	m.scans = append(m.scans, sideMark)
	return m, nil
}

// Len is the number of pairs.
func (m *Mask) Len() int { return len(m.pairs) }

// Apply replaces every pair, in order.
func (m *Mask) Apply(s string) string {
	for _, p := range m.pairs {
		s = strings.ReplaceAll(s, p[0], p[1])
	}
	return s
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// Scan lists "name:line: term" for every term left in text, case-insensitive;
// a match counts as a whole word on each edge that is a letter, digit or "_".
func (m *Mask) Scan(name, text string) []string {
	var out []string
	for n, line := range strings.Split(text, "\n") {
		type hit struct {
			at   int
			term string
		}
		var hits []hit
		for _, re := range m.scans {
			for _, ix := range re.FindAllStringIndex(line, -1) {
				s, e := ix[0], ix[1]
				first, _ := utf8.DecodeRuneInString(line[s:e])
				last, _ := utf8.DecodeLastRuneInString(line[s:e])
				if prev, _ := utf8.DecodeLastRuneInString(line[:s]); isWord(first) && isWord(prev) && s > 0 {
					continue
				}
				if next, _ := utf8.DecodeRuneInString(line[e:]); isWord(last) && isWord(next) && e < len(line) {
					continue
				}
				hits = append(hits, hit{s, line[s:e]})
			}
		}
		slices.SortStableFunc(hits, func(a, b hit) int { return a.at - b.at })
		prev := -1
		for _, h := range hits {
			if h.at == prev { // the same occurrence found by two terms
				continue
			}
			prev = h.at
			out = append(out, fmt.Sprintf("%s:%d: %s", name, n+1, h.term))
		}
	}
	return out
}
