package lint

import (
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleDirectionBehind: a decision came into force after a person last
// confirmed the direction of the project, or two directions are in force at
// once, which only two machines at the same time can write (F-0749).
const RuleDirectionBehind = "direction-behind"

func directionFindings(decisions []store.Decision) []Finding {
	var current []store.Decision
	for _, d := range decisions {
		if d.State == domain.DecisionActive && d.IsDirection() {
			current = append(current, d)
		}
	}
	var out []Finding
	for i, d := range current {
		if i > 0 {
			out = append(out, Finding{Rule: RuleDirectionBehind, Entity: d.ID, Detail: fmt.Sprintf(
				"%s and %s are both the direction of the project, and there is only one — supersede the one that no longer holds: 'cerne decision supersede <old id> --by <the other> --reason \"…\"'", current[0].ID, d.ID)})
		}
		at := d.ConfirmedAt()
		if at.IsZero() { // a draft: the session start says so
			continue
		}
		var newer []string
		for _, o := range decisions {
			if o.State == domain.DecisionActive && !o.IsDirection() && o.CreatedAt.After(at) {
				newer = append(newer, o.ID)
			}
		}
		if len(newer) > 0 {
			keep := "cerne decision keep " + d.ID
			out = append(out, Finding{Rule: RuleDirectionBehind, Entity: d.ID, Fix: keep, Detail: fmt.Sprintf(
				"%s, the direction of the project, was last confirmed on %s, before %s — read it again: if it still holds, a person confirms it with '%s'; if not, write a new one and supersede it", d.ID, at.Format(time.DateOnly), strings.Join(newer, ", "), keep)})
		}
	}
	return out
}
