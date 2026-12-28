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
	done, last := 0, -1 // copied up to here; where the last qualified id ended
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
				// A list of ids (F-0001/F-0002, a highlight closing on the
				// first one included) is not a path.
				if last != open-1 && (last < 0 || text[last:open-1] != "»") {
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
		b.WriteString(text[done:start])
		b.WriteString(base + ":")
		done, last = start, end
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

// markedIDRe is an id as a search snippet may carry it: the highlight marks
// («») split it where the index splits words.
var markedIDRe = regexp.MustCompile(`«*(?i:` + FeatureIDPrefix() + `|RB|HO|CV|[DRNHCPIQW])[«»]*-[«»]*[0-9]{4,}»*`)

// QualifyMarkedIDs is QualifyIDs over a search snippet: a mark that touches an
// id moves outside the whole of it first.
func QualifyMarkedIDs(base, snippet string) string {
	whole := markedIDRe.ReplaceAllStringFunc(snippet, func(m string) string {
		open, closed := strings.Count(m, "«"), strings.Count(m, "»")
		id := strings.NewReplacer("«", "", "»", "").Replace(m)
		if open > 0 && open >= closed {
			id = "«" + id
		}
		if closed > 0 && closed >= open {
			id += "»"
		}
		return id
	})
	return QualifyIDs(base, whole)
}
