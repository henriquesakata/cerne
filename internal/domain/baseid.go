package domain

import (
	"regexp"
	"strings"
)

// The ids of a linked base (F-0763) carry the base's name before a colon:
// plat:N-0136. This file is the one place that splits and writes them.

// entityIDPattern is the id of any kind of entity.
var entityIDPattern = `(?:` + FeatureIDPrefix() + `|RB|HO|CV|[DRNHCPIQW])-[0-9]{4,}`

var (
	qualifiedIDRe = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*):((?:[a-z][a-z0-9-]*:)*)((?i:` + entityIDPattern + `))$`)
	// textIDRe is an id in running text, with the base names it already has.
	textIDRe = regexp.MustCompile(`(?:[a-z][a-z0-9-]*:)*(?i:` + entityIDPattern + `)`)
	// jsonEscapeRe is an escape that ends right before an id in encoded JSON.
	jsonEscapeRe = regexp.MustCompile(`\\(?:[nrt]|u[0-9a-fA-F]{4})$`)
)

// SplitQualifiedID splits plat:N-0136 into the base and the upper-cased id; ok
// is false for anything that is not one such id whole. An id qualified twice
// (plat:outra:N-0001) keeps the second name in id.
func SplitQualifiedID(s string) (base, id string, ok bool) {
	m := qualifiedIDRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", "", false
	}
	return strings.ToLower(m[1]), m[2] + strings.ToUpper(m[3]), true
}

// QualifyIDs puts base: before every entity id in text — plain or encoded
// JSON —, so an id copied from a linked base opens the right document. An id
// inside an address (://) or a path (after "/") is left as it is.
func QualifyIDs(base, text string) string {
	var b strings.Builder
	done := 0
	for _, id := range idsToQualify(text) {
		b.WriteString(text[done:id[0]])
		b.WriteString(base + ":")
		done = id[0]
	}
	b.WriteString(text[done:])
	return b.String()
}

// idsToQualify is where in text the ids are that QualifyIDs names, each with
// the chain of names it already has: the one place that says which they are.
func idsToQualify(text string) (ids [][2]int) {
	last := -1 // where the last one ended
	for _, m := range textIDRe.FindAllStringIndex(text, -1) {
		start, end := m[0], m[1]
		after := end
		for after < len(text) && text[after] == '_' { // _N-0001_ is italics
			after++
		}
		if after < len(text) && isIDByte(text[after]) {
			continue
		}
		open := underscoresBefore(text, start)
		before := text[:open]
		if open > 0 && !jsonEscapeRe.MatchString(before[max(0, open-6):]) {
			switch c := text[open-1]; {
			case c == '/':
				if last != open-1 { // a list of ids (F-0001/F-0002) is not a path
					continue
				}
			case isIDByte(c) || c == '-':
				continue
			}
		}
		// The word the id sits in, back to a space, a quote or an escape.
		if last != open-1 && strings.Contains(before[strings.LastIndexAny(before, " \t\r\n\"'(<\\")+1:], "://") {
			continue
		}
		ids = append(ids, [2]int{start, end})
		last = end
	}
	return ids
}

// QualifyMarkedIDs is QualifyIDs over a search snippet, whose highlight marks
// («») fall anywhere, inside an id too: the ids are found in the text without
// them, and each mark goes back where it was, those inside an id to its edges.
func QualifyMarkedIDs(base, snippet string) string {
	type mark struct {
		at int // in the text without marks
		r  rune
	}
	var plain strings.Builder
	var marks []mark
	for _, r := range snippet {
		if r == '«' || r == '»' {
			marks = append(marks, mark{plain.Len(), r})
		} else {
			plain.WriteRune(r)
		}
	}
	text := plain.String()
	var b strings.Builder
	done, next := 0, 0 // copied up to here; the first mark still to place
	put := func(at int, s string) {
		b.WriteString(text[done:at])
		b.WriteString(s)
		done = at
	}
	for _, id := range idsToQualify(text) {
		for ; next < len(marks) && marks[next].at <= id[0]; next++ {
			put(marks[next].at, string(marks[next].r))
		}
		var inside []rune
		for ; next < len(marks) && marks[next].at < id[1]; next++ {
			// A highlight that closes and reopens inside the id is one.
			if n := len(inside); n > 0 && inside[n-1] == '»' && marks[next].r == '«' {
				inside = inside[:n-1]
				continue
			}
			inside = append(inside, marks[next].r)
		}
		open := strings.Repeat("«", strings.Count(string(inside), "«"))
		put(id[0], open+base+":")
		put(id[1], strings.Repeat("»", strings.Count(string(inside), "»")))
	}
	for ; next < len(marks); next++ {
		put(marks[next].at, string(marks[next].r))
	}
	b.WriteString(text[done:])
	return b.String()
}

// underscoresBefore is where the run of "_" right before at starts.
func underscoresBefore(text string, at int) int {
	for at > 0 && text[at-1] == '_' {
		at--
	}
	return at
}

func isIDByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

var (
	plainIDRe  = regexp.MustCompile(`^(?i:` + entityIDPattern + `)$`)
	relationRe = regexp.MustCompile(`:[a-z-]+$`)
)

// BaseIDArgument is the first id of a linked base in a command's argument: the
// value is that id, or a list of ids holding it (each may carry a ":relation").
// Text that only cites one is not.
func BaseIDArgument(value string) (base, id string, ok bool) {
	for part := range strings.SplitSeq(value, ",") {
		part = strings.TrimSpace(part)
		if _, _, qualified := SplitQualifiedID(part); !qualified && !plainIDRe.MatchString(part) {
			part = relationRe.ReplaceAllString(part, "")
		}
		if b, i, qualified := SplitQualifiedID(part); qualified {
			if !ok {
				base, id, ok = b, i, true
			}
		} else if !plainIDRe.MatchString(part) {
			return "", "", false
		}
	}
	return base, id, ok
}

// CitesBase reports whether text names an id of the base.
func CitesBase(base, text string) bool {
	for _, m := range textIDRe.FindAllStringIndex(text, -1) {
		// The match holds the whole chain of names; a word glued before it
		// (splat:) is another base.
		at := underscoresBefore(text, m[0])
		glued := at > 0 && (isIDByte(text[at-1]) || text[at-1] == '-')
		if !glued && strings.HasPrefix(text[m[0]:m[1]], base+":") {
			return true
		}
	}
	return false
}
