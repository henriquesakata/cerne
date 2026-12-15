package lint

import (
	"fmt"
	"time"
)

// RuleCitedCodeChanged flags an active note or decision that cites a file
// which changed in git after the entity was written or last confirmed
// (F-0619). Advisory: the code may have moved without invalidating the text,
// and the curator answers with errata, keep or supersede. A durable note is
// flagged too — the code it cites did change.
const RuleCitedCodeChanged = "cited-code-changed"

// CitedEntity is an active note or decision with the files its text cites and
// the dates that say when it was last true: written, corrected, confirmed.
// Zero times are absent.
type CitedEntity struct {
	Kind, ID                  string // Kind is "note" or "decision"
	Paths                     []string
	Created, Errata, Reviewed time.Time
}

// CodeChange is the last git change of a path, as gitback reports it.
type CodeChange struct {
	SHA    string
	At     time.Time
	Exists bool
}

// CitedCodeFindings is pure: changes maps a path to its last change, and a
// path absent from it has no history in this repository (it cites another
// project) and is ignored. The reference of an entity is the newest of its
// dates, never before since — the day the rule entered, so the stock that
// existed then is not flagged at once (criterion 5, like reviewDueSince).
func CitedCodeFindings(ents []CitedEntity, changes map[string]CodeChange, since time.Time) []Finding {
	var out []Finding
	for _, e := range ents {
		ref := since
		for _, t := range []time.Time{e.Created, e.Errata, e.Reviewed} {
			if t.After(ref) {
				ref = t
			}
		}
		for _, p := range e.Paths {
			c, ok := changes[p]
			if !ok || !c.At.After(ref) {
				continue
			}
			what := "changed"
			if !c.Exists {
				what = "was removed"
			}
			fix := "cerne " + e.Kind + " keep " + e.ID
			out = append(out, Finding{Rule: RuleCitedCodeChanged, Entity: e.ID, Fix: fix, Detail: fmt.Sprintf(
				"%s %s cites %s, which %s on %s (commit %.7s), after the %s reference — read it again, then 'cerne %s errata %s' to correct it, '%s' to confirm it, or 'cerne %s supersede %s' to replace it",
				e.Kind, e.ID, p, what, c.At.Format(time.DateOnly), c.SHA, ref.Format(time.DateOnly), e.Kind, e.ID, fix, e.Kind, e.ID)})
		}
	}
	return out
}
