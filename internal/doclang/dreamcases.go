package doclang

import (
	"slices"
	"strings"
)

// DreamCaseGroup is the cases of an example of a check that one comment heads.
// Head is "" for the cases before any comment.
type DreamCaseGroup struct {
	Head  string
	Cases []string
}

// dreamCommentLine reports whether a line says where or when the cases below
// it hold, and is no case. `--flag value` and `#include` are cases.
func dreamCommentLine(line string) bool {
	for _, p := range []string{"//", "# ", "-- ", "/*", "<!--"} {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

// DreamExampleGroups reads an example of a check as one case per non-blank
// line. A run of comment lines heads the cases below it, up to the next
// comment; a heading with no case below it is dropped. A case keeps its indentation.
func DreamExampleGroups(text string) []DreamCaseGroup {
	var out []DreamCaseGroup
	for _, line := range strings.Split(text, "\n") {
		n, flat := len(out), strings.TrimSpace(line)
		switch {
		case flat == "":
		case !dreamCommentLine(flat):
			if n == 0 {
				out, n = append(out, DreamCaseGroup{}), 1
			}
			out[n-1].Cases = append(out[n-1].Cases, line) // the indentation of a case is part of it
		case n > 0 && len(out[n-1].Cases) == 0 && out[n-1].Head != "":
			out[n-1].Head += "\n" + flat // the run of comments goes on
		default:
			out = append(out, DreamCaseGroup{Head: flat})
		}
	}
	return slices.DeleteFunc(out, func(g DreamCaseGroup) bool { return len(g.Cases) == 0 })
}
