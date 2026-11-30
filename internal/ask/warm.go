package ask

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/index"
)

// ErrWarmStalled: a warm round ended with no passage embedded that the
// previous one had not, so another round would not progress either.
var ErrWarmStalled = errors.New("semantic: a round embedded no new passage")

// Warm embeds every passage of the index at dbPath that has no vector for
// opts.Model yet (F-0533), in rounds of opts.Budget: each round is one
// index.EnsureVectors call, whose batches are sized to fit the round, so no
// request nears the embedder's own timeout on a slow machine. It writes one
// line per round that leaves passages behind and a last line with the total
// and the time taken. Vectors stored before a cancel or a failure stay.
func Warm(ctx context.Context, dbPath string, opts RetrieveOptions, out io.Writer) error {
	start := time.Now()
	prev := -1
	for {
		done, missing, err := index.EnsureVectors(ctx, dbPath, opts.VecPath, opts.Model, opts.Embed, opts.Budget)
		if err != nil {
			return oneLineErr{err}
		}
		total := done + missing
		if missing == 0 {
			fmt.Fprintf(out, "semantic: all %d passages embedded in %s\n", total, time.Since(start).Round(time.Second))
			return nil
		}
		fmt.Fprintf(out, "semantic: %d of %d passages embedded\n", done, total)
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %d of %d passages embedded; cerne ask --warm again embeds the rest", ctx.Err(), done, total)
		}
		if done <= prev {
			return fmt.Errorf("%w (%d of %d embedded)", ErrWarmStalled, done, total)
		}
		prev = done
	}
}

// oneLineErr keeps an embedder failure on one line (a response body may carry
// newlines) without losing what it wraps.
type oneLineErr struct{ error }

func (e oneLineErr) Error() string { return strings.Join(strings.Fields(e.error.Error()), " ") }
func (e oneLineErr) Unwrap() error { return e.error }
