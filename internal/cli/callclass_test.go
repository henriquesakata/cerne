package cli

import (
	"errors"
	"fmt"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0665 crit. 1, 2: a failed call is classed by the sentinel the command
// returned, never by its text.
func TestClassifyCallReasons(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"findings", fmt.Errorf("lint: %w", app.ErrFindings), app.CallFindings},
		{"duplicate title", fmt.Errorf("%w: F-0001 (backlog)", app.ErrDuplicateTitle), app.CallDuplicate},
		{"similar", fmt.Errorf("feature new: %w", app.ErrSimilarExists), app.CallDuplicate},
		{"conflict", &app.ConflictError{}, app.CallConflict},
		{"content conflict", &app.ContentConflictError{}, app.CallConflict},
		{"idea stale", fmt.Errorf("%w: I-0001", app.ErrIdeaStale), app.CallConflict},
		{"show not found", fmt.Errorf("feature F-9999: %w", fmt.Errorf("%w: F-9999", store.ErrNotFound)), app.CallNotFound},
		{"cli prefix", fmt.Errorf("%q: %w", "X-1", ErrUnknownIDPrefix), app.CallNotFound},
		{"store prefix", store.ErrUnknownIDPrefix, app.CallNotFound},
		{"parent", app.ErrParentNotFound, app.CallNotFound},
		{"fixes", app.ErrFixesNotFound, app.CallNotFound},
		{"log work", app.ErrLogWorkNotFound, app.CallNotFound},
		{"stale approval", fmt.Errorf("%w: F-0001 — a human re-approves it", app.ErrApprovalStale), app.CallStaleApproval},
		{"text only: problems", errors.New("3 problem(s) found"), app.CallOther},
		{"text only: conflict", errors.New("1 document(s) in conflict"), app.CallOther},
		{"text only: not found", errors.New("feature F-9999 not found in backend"), app.CallOther},
		{"text only: duplicate", errors.New("a live feature with this title already exists"), app.CallOther},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, word, sug := classifyCall(nil, c.err)
			if got != c.want || word != "" || sug != "" {
				t.Fatalf("classifyCall = %q %q %q, want %q", got, word, sug, c.want)
			}
		})
	}
}
