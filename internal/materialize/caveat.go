package materialize

import (
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// CaveatLine is the one line a caveat (CV-, F-0699) shows up as on the board,
// in CONTEXT.md and in the hook blocks: "CV-NNNN until <date> — <gist>", or,
// past the date, "CV-NNNN OVERDUE since <date> — <gist> (close or extend)".
func CaveatLine(c store.Caveat, today time.Time) string {
	gist := strings.Join(strings.Fields(c.Gist), " ")
	if domain.CaveatOverdue(c.Until, today) {
		return fmt.Sprintf("%s OVERDUE since %s — %s (close or extend)", c.ID, c.Until, gist)
	}
	return fmt.Sprintf("%s until %s — %s", c.ID, c.Until, gist)
}

// caveatLines are the active caveats' lines, in id order (the board section).
func caveatLines(cs []store.Caveat, now time.Time) []string {
	var out []string
	for _, c := range cs {
		if c.State == domain.CaveatActive {
			out = append(out, CaveatLine(c, now))
		}
	}
	return out
}

// RenderCaveats is the board's "## Caveats" section alone, for a subagent,
// which gets no board, and for the hooks that list the work themselves, in at
// most room characters; "" without an active caveat.
func RenderCaveats(cs []store.Caveat, now time.Time, room int) (string, error) {
	return fitBoard("caveats", boardData{Caveats: caveatLines(cs, now)}, room)
}
