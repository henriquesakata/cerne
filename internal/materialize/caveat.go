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
