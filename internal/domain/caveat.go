package domain

import (
	"errors"
	"fmt"
	"time"
)

// CaveatState is the lifecycle state of a caveat (CV-, F-0699): a temporary
// project-wide warning with a mandatory review date. Overdue is not a state:
// it is computed (active and past the date), so it keeps showing, marked,
// until someone closes or extends it.
type CaveatState string

const (
	CaveatActive   CaveatState = "active"
	CaveatResolved CaveatState = "resolved"
	CaveatDropped  CaveatState = "dropped"
)

// ActionExtend moves a caveat's review date, staying active (F-0699).
// ActionResolve (done) and ActionDrop are shared with the pending FSM.
const ActionExtend Action = "extend"

var caveatTransitions = map[CaveatState]map[Action]CaveatState{
	CaveatActive: {
		ActionResolve: CaveatResolved,
		ActionDrop:    CaveatDropped,
		ActionExtend:  CaveatActive,
	},
	// Terminal states: present with no actions, so they report
	// ErrInvalidTransition rather than ErrUnknownState.
	CaveatResolved: {},
	CaveatDropped:  {},
}

// TransitionCaveat returns the state reached by applying action to from.
func TransitionCaveat(from CaveatState, action Action) (CaveatState, error) {
	actions, ok := caveatTransitions[from]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownState, from)
	}
	to, ok := actions[action]
	if !ok {
		return "", fmt.Errorf("%w: cannot %s from %s", ErrInvalidTransition, action, from)
	}
	return to, nil
}

// MaxCaveatDays caps a caveat's review date, counted from today: a warning
// that holds longer is durable knowledge, a note.
const MaxCaveatDays = 30

// CaveatDateLayout is the review date's form, a calendar day.
const CaveatDateLayout = "2006-01-02"

var (
	// ErrCaveatUntilFormat is a review date that is not YYYY-MM-DD.
	ErrCaveatUntilFormat = errors.New("--until must be a date, YYYY-MM-DD")
	// ErrCaveatUntilPast is a review date before today.
	ErrCaveatUntilPast = errors.New("--until is in the past")
	// ErrCaveatUntilTooFar is a review date past today + MaxCaveatDays.
	ErrCaveatUntilTooFar = errors.New("--until is too far")
)

// day is t's calendar day in its own location, as a UTC midnight.
func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ValidateCaveatUntil checks a review date against today's calendar day: from
// today up to today + MaxCaveatDays. It returns the date in canonical form.
func ValidateCaveatUntil(until string, today time.Time) (string, error) {
	u, err := time.Parse(CaveatDateLayout, until)
	if err != nil {
		return "", fmt.Errorf("%w: %q", ErrCaveatUntilFormat, until)
	}
	t := day(today)
	switch {
	case u.Before(t):
		return "", fmt.Errorf("%w: %s is before today (%s)", ErrCaveatUntilPast, until, t.Format(CaveatDateLayout))
	case u.After(t.AddDate(0, 0, MaxCaveatDays)):
		return "", fmt.Errorf("%w: %s is past today + %d days (%s) — a warning that holds longer is a note", ErrCaveatUntilTooFar, until, MaxCaveatDays, t.AddDate(0, 0, MaxCaveatDays).Format(CaveatDateLayout))
	}
	return u.Format(CaveatDateLayout), nil
}

// CaveatOverdue reports whether today's calendar day is past the review date
// until; an unreadable date is never overdue.
func CaveatOverdue(until string, today time.Time) bool {
	u, err := time.Parse(CaveatDateLayout, until)
	return err == nil && day(today).After(u)
}
