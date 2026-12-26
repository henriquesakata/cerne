package domain

import "slices"

// AbandonedStates are the states of what the project no longer follows
// (F-0746): brief, ask and search leave them out unless history is asked for.
// A delivered card is not abandoned.
var AbandonedStates = []string{string(StateSuperseded), string(StateRejected), string(ReferenceObsolete), string(DecisionRetired)}

// Abandoned reports whether state is one of AbandonedStates.
func Abandoned(state string) bool { return slices.Contains(AbandonedStates, state) }
