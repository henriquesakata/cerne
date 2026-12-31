package app

import (
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// A check of a bug or a read of a spec that was announced and not answered
// (F-0821). The agent announces it: cerne starts no agent (D-0013).

// The kinds of RunningCheck.
const (
	KindBugCheck   = "bug_check"
	KindSpecReview = "spec_review"

	eventBugCheckStarted   = "feature.bug_check_started"
	eventSpecReviewStarted = "feature.spec_review_started"
)

// RunningCheck is one in progress on a card: its kind and when it was announced.
type RunningCheck struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
}

// checkGoneAfter is when an announcement with no answer stops counting.
const checkGoneAfter = 4 * time.Hour

// announced is what each event says of which kind: started, or answered.
var announced = map[string]struct {
	kind    string
	started bool
}{
	eventBugCheckStarted:   {KindBugCheck, true},
	eventBugChecked:        {KindBugCheck, false},
	eventSpecReviewStarted: {KindSpecReview, true},
	eventSpecReviewed:      {KindSpecReview, false},
}

// RunningChecks is, by card id, what is in progress at now, oldest first: the
// last start of a kind with no answer of that kind after it, on a card still
// in a state that takes the answer.
func RunningChecks(events []domain.Event, features []store.Feature, now time.Time) map[string][]RunningCheck {
	type key struct{ id, kind string }
	started, answered := map[key]time.Time{}, map[key]time.Time{}
	for _, ev := range events {
		a, ok := announced[ev.Type]
		if !ok {
			continue
		}
		last := answered
		if a.started {
			last = started
		}
		if k := (key{ev.EntityID, a.kind}); ev.At.After(last[k]) {
			last[k] = ev.At
		}
	}
	out := map[string][]RunningCheck{}
	for _, f := range features {
		for _, kind := range []string{KindBugCheck, KindSpecReview} {
			at := started[key{f.ID, kind}]
			if at.After(answered[key{f.ID, kind}]) && now.Sub(at) < checkGoneAfter && takesAnswer(f.State, kind) {
				out[f.ID] = append(out[f.ID], RunningCheck{kind, at})
			}
		}
		slices.SortStableFunc(out[f.ID], func(a, b RunningCheck) int { return a.At.Compare(b.At) })
	}
	return out
}

// takesAnswer reports a card state in which an announcement of kind still waits.
func takesAnswer(state domain.FeatureState, kind string) bool {
	if kind == KindBugCheck {
		return state == domain.StateCandidate
	}
	return state != domain.StateDone && state != domain.StateRejected && state != domain.StateSuperseded
}
