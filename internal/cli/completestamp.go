package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
)

// completeStamp is the cost stamp of one complete (F-0402): read before the
// transition takes any lock, written in its commit (F-0805).
type completeStamp struct {
	ctx   projCtx
	id    string
	o     stampOutcome
	err   error
	write *app.CostStamp // nil when there is nothing to write
}

// readCompleteStamp reads the cost the command will stamp, judging the card as
// the implemented one it is about to be; nil when the command stamps nothing.
func readCompleteStamp(cmd *cobra.Command, ctx projCtx, id string, action domain.Action, noStamp bool) *completeStamp {
	if action != domain.ActionComplete || noStamp || demoSeeding(cmd) {
		return nil
	}
	// An epic sums its children's stamps, which other machines push.
	if strings.HasPrefix(id, "E-") {
		_ = gitback.SafePull(ctx.repoDir) // offline reads what the clone holds
	}
	c := &completeStamp{ctx: ctx, id: id}
	r, _, err := readStamp(ctx, id, domain.StateImplemented)
	c.o, c.err = stampOutcome{report: r}, err
	switch {
	case err != nil:
	case r.Source == "stamp": // the anchor holds more than the transcripts
		c.o.kind = stampKeptHigher
	default:
		c.write = app.NewCostStamp(ctx.projDir, cost.ReasonStamp, func(result string) (string, error) {
			return cost.Stamp(result, r)
		})
	}
	return c
}

// writing is what the transition is to write, nil-safe.
func (c *completeStamp) writing() *app.CostStamp {
	if c == nil {
		return nil
	}
	return c.write
}

// report runs once the push was accepted, the one moment the local snapshot
// may go, and prints the stamp's line.
func (c *completeStamp) report(w io.Writer, done bool) {
	if c == nil {
		return
	}
	if c.err == nil {
		c.settle()
	}
	fmt.Fprintln(w, completeStampLine(c.id, c.o, c.err, done))
}

func (c *completeStamp) settle() {
	if s := c.write; s != nil {
		switch {
		case errors.Is(s.Err, cost.ErrStampWouldLower):
			c.o.kind = stampLowerRefused
		case s.Err != nil:
			c.err = s.Err
			return
		case s.Changed:
			c.o.kind = stampWritten
		default:
			c.o.kind = stampUnchanged
		}
	}
	c.err = cost.DropSnapshot(filepath.Dir(c.ctx.repoDir), c.id)
}
