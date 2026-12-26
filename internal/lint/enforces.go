package lint

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/mdlink"
)

// EnforceMarkWord opens the mark that ties a check to the note or decision
// whose rule it confirms (F-0754).
const EnforceMarkWord = "cerne:enforces"

// EnforceMark is one note or decision that a check of the project says it
// enforces. CI: the check only fails after the push.
type EnforceMark struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Line int    `json:"line"`
	CI   bool   `json:"ci,omitempty"`
}

var (
	// The mark opens its comment line: a string or a sentence that quotes it is
	// about a mark, and is none.
	enforceLineRe = regexp.MustCompile(`^\s*(?://+|/\*+|#+|--|\*|;+|<!--)\s*` + EnforceMarkWord + `\s+(.*)$`)
	enforceIDRe   = regexp.MustCompile(`^[\s,]*(?:(?:and|e)\s+)?([NDnd]-\d{4,})\b\s*(\((?i:ci)\))?`)
)

// EnforceFile reports whether a mark counts in the versioned file rel: not in a
// document, where it is text about the mark.
func EnforceFile(rel string) bool {
	return !strings.HasPrefix(rel, ".docs/") && !slices.Contains([]string{".md", ".mdx", ".markdown"}, strings.ToLower(path.Ext(rel)))
}

// ParseEnforceMarks returns the marks of one file, one per id. A "(ci)"
// anywhere in a mark holds for all its ids: the side that keeps the note
// arriving.
func ParseEnforceMarks(file, text string) []EnforceMark {
	if !EnforceFile(file) || !strings.Contains(text, EnforceMarkWord) {
		return nil
	}
	var out []EnforceMark
	for i, line := range strings.Split(text, "\n") {
		m := enforceLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		var ids []string
		ci := false
		for rest := m[1]; ; {
			t := enforceIDRe.FindStringSubmatch(rest)
			if t == nil {
				break
			}
			if id := mdlink.CanonicalID(t[1]); !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
			ci = ci || t[2] != ""
			rest = rest[len(t[0]):]
		}
		for _, id := range ids {
			out = append(out, EnforceMark{ID: id, File: file, Line: i + 1, CI: ci})
		}
	}
	return out
}
