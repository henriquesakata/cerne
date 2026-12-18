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
	pairs   [][2]string
	scans   []*regexp.Regexp // the from terms
	project *regexp.Regexp   // nil without a project
}

// ParseMask reads "from==>to" lines (blank lines skipped, no comments);
// project is the name Scan looks for where it tells the sides apart.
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
		m.project = regexp.MustCompile("(?i)" + regexp.QuoteMeta(project))
	}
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

type hit struct {
	at   int
	term string
}

// find lists the matches of res in text, in res order, that are whole words
// on each edge that is a letter, digit or "_".
func find(text string, res ...*regexp.Regexp) []hit {
	var hits []hit
	for _, re := range res {
		for _, ix := range re.FindAllStringIndex(text, -1) {
			s, e := ix[0], ix[1]
			first, _ := utf8.DecodeRuneInString(text[s:e])
			last, _ := utf8.DecodeLastRuneInString(text[s:e])
			if prev, _ := utf8.DecodeLastRuneInString(text[:s]); isWord(first) && isWord(prev) && s > 0 {
				continue
			}
			if next, _ := utf8.DecodeRuneInString(text[e:]); isWord(last) && isWord(next) && e < len(text) {
				continue
			}
			hits = append(hits, hit{s, text[s:e]})
		}
	}
	return hits
}

// names reports whether text holds the project name as a whole word.
func (m *Mask) names(text string) bool {
	return m.project != nil && len(find(text, m.project)) > 0
}

// Scan lists "name:line: term" for every term left in text, case-insensitive:
// the from terms, the side marks and, with project, the project name.
func (m *Mask) Scan(name, text string, project bool) []string {
	res := slices.Clone(m.scans)
	if project && m.project != nil {
		res = append(res, m.project)
	}
	res = append(res, sideMark)
	var out []string
	for n, line := range strings.Split(text, "\n") {
		hits := find(line, res...)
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
