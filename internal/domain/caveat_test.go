package domain

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// F-0699 crit. 4: done, drop and extend act on an active caveat only.
func TestTransitionCaveat(t *testing.T) {
	cases := []struct {
		name    string
		from    CaveatState
		action  Action
		want    CaveatState
		wantErr error
	}{
		{"active done", CaveatActive, ActionResolve, CaveatResolved, nil},
		{"active drop", CaveatActive, ActionDrop, CaveatDropped, nil},
		{"active extend", CaveatActive, ActionExtend, CaveatActive, nil},
		{"active promote refused", CaveatActive, ActionPromote, "", ErrInvalidTransition},
		{"resolved done", CaveatResolved, ActionResolve, "", ErrInvalidTransition},
		{"resolved extend", CaveatResolved, ActionExtend, "", ErrInvalidTransition},
		{"dropped drop", CaveatDropped, ActionDrop, "", ErrInvalidTransition},
		{"dropped extend", CaveatDropped, ActionExtend, "", ErrInvalidTransition},
		{"unknown state", CaveatState("bogus"), ActionResolve, "", ErrUnknownState},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := TransitionCaveat(tc.from, tc.action)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %s, %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestValidStatesCaveat(t *testing.T) {
	states, ok := ValidStates("caveat")
	if !ok || !slices.Equal(states, []string{"active", "resolved", "dropped"}) {
		t.Fatalf("ValidStates(caveat) = %v, %v", states, ok)
	}
}

// F-0699 crit. 1 and 4: the review date is today up to today + 30 days.
func TestValidateCaveatUntil(t *testing.T) {
	// Late in the evening, local: the calendar day is what counts.
	today := time.Date(2026, 12, 21, 23, 30, 0, 0, time.FixedZone("BRT", -3*3600))
	cases := []struct {
		until   string
		wantErr error
	}{
		{"2026-12-21", nil},
		{"2026-12-28", nil},
		{"2027-01-20", nil}, // today + 30
		{"2026-12-20", ErrCaveatUntilPast},
		{"2027-01-21", ErrCaveatUntilTooFar}, // today + 31
		{"21/12/2026", ErrCaveatUntilFormat},
		{"", ErrCaveatUntilFormat},
	}
	for _, tc := range cases {
		got, err := ValidateCaveatUntil(tc.until, today)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ValidateCaveatUntil(%q) err = %v, want %v", tc.until, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.until {
			t.Errorf("ValidateCaveatUntil(%q) = %q, %v", tc.until, got, err)
		}
	}
}

// F-0699 crit. 5 and 10: overdue is computed — the day after the review date.
func TestCaveatOverdue(t *testing.T) {
	today := time.Date(2026, 12, 21, 1, 0, 0, 0, time.UTC)
	for until, want := range map[string]bool{"2026-12-20": true, "2026-12-21": false, "2026-12-22": false, "garbage": false} {
		if got := CaveatOverdue(until, today); got != want {
			t.Errorf("CaveatOverdue(%q) = %v, want %v", until, got, want)
		}
	}
}
