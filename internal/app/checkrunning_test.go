package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0821 crit. 4: what is in progress is the last start with no answer of its
// kind after it, on a card still in a state that takes the answer, for 4 h.
func TestRunningChecks(t *testing.T) {
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	ev := func(typ string, after time.Duration) domain.Event {
		return domain.Event{EntityID: "B-0001", Type: typ, At: t0.Add(after)}
	}
	check, read := ev("feature.bug_check_started", 0), ev("feature.spec_review_started", time.Minute)
	bug := RunningCheck{KindBugCheck, t0}
	spec := RunningCheck{KindSpecReview, t0.Add(time.Minute)}
	for name, c := range map[string]struct {
		events []domain.Event
		state  domain.FeatureState
		now    time.Duration
		want   []RunningCheck
	}{
		"started":                {events: []domain.Event{check}, want: []RunningCheck{bug}},
		"answered":               {events: []domain.Event{check, ev("feature.bug_checked", time.Minute)}},
		"answer before start":    {events: []domain.Event{ev("feature.bug_checked", -time.Minute), check}, want: []RunningCheck{bug}},
		"started again":          {events: []domain.Event{check, ev("feature.bug_checked", time.Minute), ev("feature.bug_check_started", 2*time.Minute)}, want: []RunningCheck{{KindBugCheck, t0.Add(2 * time.Minute)}}},
		"the count restarts":     {events: []domain.Event{check, ev("feature.bug_check_started", 5*time.Minute)}, want: []RunningCheck{{KindBugCheck, t0.Add(5 * time.Minute)}}},
		"log out of order":       {events: []domain.Event{ev("feature.bug_checked", time.Minute), check}},
		"answer of another kind": {events: []domain.Event{check, ev("feature.spec_reviewed", time.Minute)}, want: []RunningCheck{bug}},
		"another card":           {events: []domain.Event{{EntityID: "B-0002", Type: "feature.bug_check_started", At: t0}}},
		"both, oldest first":     {events: []domain.Event{read, check}, want: []RunningCheck{bug, spec}},
		"bug left candidate":     {events: []domain.Event{check, read}, state: domain.StateApproved, want: []RunningCheck{spec}},
		"read, in development":   {events: []domain.Event{read}, state: domain.StateInDevelopment, want: []RunningCheck{spec}},
		"done":                   {events: []domain.Event{check, read}, state: domain.StateDone},
		"rejected":               {events: []domain.Event{check, read}, state: domain.StateRejected},
		"superseded":             {events: []domain.Event{check, read}, state: domain.StateSuperseded},
		"3h59":                   {events: []domain.Event{check}, now: 3*time.Hour + 59*time.Minute, want: []RunningCheck{bug}},
		"4h":                     {events: []domain.Event{check}, now: 4 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			if c.state == "" {
				c.state = domain.StateCandidate
			}
			if c.now == 0 {
				c.now = 10 * time.Minute
			}
			got := RunningChecks(c.events, []store.Feature{{ID: "B-0001", State: c.state}}, t0.Add(c.now))["B-0001"]
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
