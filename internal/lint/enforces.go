package lint

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/store"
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
	enforceLineRe = regexp.MustCompile(`^\s*(?:\{\s*)?(?://+!?|/\*+!?|#+!?|--|\*|;+|<!--)\s*` + EnforceMarkWord + `\s+(.*)$`)
	enforceIDRe   = regexp.MustCompile(`^[\s,]*(?:(?:and|e)\s+)?([NDnd]-\d{4,})\b\s*(?:\((?i:ci)\))?`)
	enforceCIRe   = regexp.MustCompile(`(?i)\(ci\)`)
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
		ci := enforceCIRe.MatchString(m[1])
		for rest := m[1]; ; {
			t := enforceIDRe.FindStringSubmatch(rest)
			if t == nil {
				break
			}
			if id := mdlink.CanonicalID(t[1]); !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
			rest = rest[len(t[0]):]
		}
		for _, id := range ids {
			out = append(out, EnforceMark{ID: id, File: file, Line: i + 1, CI: ci})
		}
	}
	return out
}

// RuleEnforcesInactive: a cerne:enforces mark that cites a note or decision
// that does not exist or is no longer in force (F-0754). Advisory.
const RuleEnforcesInactive = "enforces-inactive"

// RuleEnforcesGone: an active note had a check and its mark is no longer in the
// code (F-0754). Advisory, and said once.
const RuleEnforcesGone = "enforces-gone"

// EnforceFindings is pure: marks are the project's, and gone the ids that lost
// theirs with the last file that carried it.
func EnforceFindings(marks []EnforceMark, gone map[string]string, notes []store.Note, decisions []store.Decision) []Finding {
	type known struct{ state, by string }
	all := map[string]known{}
	for _, n := range notes {
		all[n.ID] = known{string(n.State), n.SupersededBy}
	}
	for _, d := range decisions {
		all[d.ID] = known{string(d.State), d.SupersededBy}
	}
	live := func(id string) bool {
		s := all[id].state
		return s == string(domain.NoteActive) || s == string(domain.DecisionActive)
	}
	var out []Finding
	for _, m := range marks {
		if live(m.ID) {
			continue
		}
		k, found := all[m.ID]
		what, how := "does not exist", "fix the id, or remove the mark"
		if found {
			what, how = "is "+k.state, "remove the mark, or point it at the note that holds the rule now"
			by := k.by
			for seen := []string{m.ID}; by != "" && !live(by) && all[by].by != "" && !slices.Contains(seen, by); by = all[by].by {
				seen = append(seen, by)
			}
			if by != "" {
				what += ", superseded by " + by
				how = "point the mark at " + by + " if the check still confirms its rule, or remove it"
			}
		}
		out = append(out, Finding{Rule: RuleEnforcesInactive, Entity: m.ID, Detail: fmt.Sprintf(
			"%s:%d: the mark '%s %s' cites %s, which %s — %s", m.File, m.Line, EnforceMarkWord, m.ID, m.ID, what, how)})
	}
	for _, id := range slices.Sorted(maps.Keys(gone)) {
		if live(id) {
			out = append(out, Finding{Rule: RuleEnforcesGone, Entity: id, Detail: fmt.Sprintf(
				"%s had a check in %s and no file carries its mark now — if the check is gone, only the text holds the rule; if it moved, write '%s %s' next to it (said once)", id, gone[id], EnforceMarkWord, id)})
		}
	}
	return out
}
