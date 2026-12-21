package lint

import (
	"fmt"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleOverdueCaveat flags an active caveat past its review date (F-0699):
// nobody closed or extended it, so every agent still gets a warning that may
// no longer hold. Advisory: a caveat never blocks anything.
const RuleOverdueCaveat = "overdue-caveat"

func overdueCaveatFindings(cs []store.Caveat, now time.Time) []Finding {
	var out []Finding
	for _, c := range cs {
		if c.State != domain.CaveatActive || !domain.CaveatOverdue(c.Until, now) {
			continue
		}
		out = append(out, Finding{
			Rule:   RuleOverdueCaveat,
			Entity: c.ID,
			Detail: fmt.Sprintf("caveat overdue since %s (%s) — close it with 'cerne caveat done %s', or 'cerne caveat extend %s --until <date> --reason \"…\"'", c.Until, c.Title, c.ID, c.ID),
		})
	}
	return out
}
