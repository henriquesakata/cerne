package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
)

// ErrGoal is the sentinel for a work goal that is not stored (F-0835).
var ErrGoal = errors.New("invalid goal")

// goalMax is the longest goal, in characters: one line on a card.
const goalMax = 160

// cleanGoal is a goal as stored, or why it is refused.
func cleanGoal(goal string) (string, error) {
	goal = strings.TrimSpace(goal)
	if strings.ContainsFunc(goal, nameBreaking) {
		return "", fmt.Errorf("%w: it must be one line, with no line break or control character", ErrGoal)
	}
	if n := utf8.RuneCountInString(goal); n > goalMax {
		return "", fmt.Errorf("%w: it has %d characters, the limit is %d", ErrGoal, n, goalMax)
	}
	if err := refusePersonal("--goal", goal); err != nil {
		return "", fmt.Errorf("%w: %v", ErrGoal, err)
	}
	return goal, nil
}

// GoalMissing reports that a work drives two or more cards and says no goal
// (F-0835): with fewer, its title already tells.
func GoalMissing(refs []string, goal string) bool {
	cards := slices.DeleteFunc(slices.Clone(refs), func(id string) bool { return !domain.IsFeatureID(id) })
	return goal == "" && len(cards) > 1
}
