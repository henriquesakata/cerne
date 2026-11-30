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

// ErrWarmStalled: a warm batch stored no passage that the previous one had
// not, so another batch would not progress either.
var ErrWarmStalled = errors.New("semantic: a batch embedded no new passage")

// Warm embeds every passage of the index at dbPath that has no vector for
// opts.Model yet (F-0533), in one pass (F-0538): index.WarmVectors measures
// the speed on one passage, then sizes each batch to last about opts.Budget
// (the ask's own bound, well under the embedder's request timeout) at the
// speed of the whole pass, so a slow machine sends real batches and no request
// nears that timeout. It writes one line per batch that leaves passages
// behind and a last line with the total and the time taken. Vectors stored
// before a cancel or a failure stay.
func Warm(ctx context.Context, dbPath string, opts RetrieveOptions, out io.Writer) error {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	start := now()
	prev := -1
	done, missing, err := index.WarmVectors(ctx, dbPath, opts.VecPath, opts.Model, opts.Embed, opts.Budget, now, func(done, missing int) error {
		if done <= prev {
			return fmt.Errorf("%w (%d of %d embedded)", ErrWarmStalled, done, done+missing)
		}
		prev = done
		if missing > 0 {
			fmt.Fprintf(out, "semantic: %d of %d passages embedded\n", done, done+missing)
		}
		return nil
	})
	total := done + missing
	switch {
	case errors.Is(err, ErrWarmStalled):
		return err
	case err != nil:
		return oneLineErr{err}
	case missing == 0:
		fmt.Fprintf(out, "semantic: all %d passages embedded in %s\n", total, now().Sub(start).Round(time.Second))
		return nil
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %d of %d passages embedded; cerne ask --warm again embeds the rest", ctx.Err(), done, total)
	default: // the pass ends early only on a cancel or an error: these got empty vectors
		return fmt.Errorf("semantic: the embedder returned an empty vector for %d of %d passages; they stay without one", missing, total)
	}
}

// oneLineErr keeps an embedder failure on one line (a response body may carry
// newlines) without losing what it wraps.
type oneLineErr struct{ error }

func (e oneLineErr) Error() string { return strings.Join(strings.Fields(e.error.Error()), " ") }
func (e oneLineErr) Unwrap() error { return e.error }
