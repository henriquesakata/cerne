package materialize

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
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
// which gets no board; "" without an active caveat.
func RenderCaveats(cs []store.Caveat, now time.Time) (string, error) {
	tmpl, err := template.New("caveat-section").Parse(boardTemplate + `{{template "caveats" .}}`)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, boardData{Caveats: caveatLines(cs, now)}); err != nil {
		return "", err
	}
	return strings.TrimLeft(buf.String(), "\n"), nil
}
