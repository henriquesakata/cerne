package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// The board a person reads (F-0832): every open card in one group, by whose
// turn it is. The turn is NextStep's and PersonTurns' answer; the one thing
// added is the PR merge, which next <id> hands to the agent that waits for it.

// The groups, in the order the board prints them. A card goes to the first that
// takes it in this other order: on hold, the person's, then by state.
const (
	BoardYourTurn   = "YOUR TURN"
	BoardInProgress = "IN PROGRESS"
	BoardReady      = "READY"
	BoardWriting    = "BEING WRITTEN"
	BoardOnHold     = "ON HOLD"
)

// BoardGroups are the groups in the order they print.
var BoardGroups = []string{BoardYourTurn, BoardInProgress, BoardReady, BoardWriting, BoardOnHold}

// ErrNotACard is the sentinel for an id that names no card of the project.
var ErrNotACard = errors.New("not a card in this project")

// BoardCard is one card as the board places it.
type BoardCard struct {
	ID, Title, State string
	// Group is empty for a card that is closed.
	Group string
	// Why is the reason of the person's turn or of the wait; for the agent's it
	// is the next step, when one was read.
	Why string
	// MR is the PR whose merge is the person's turn.
	MR string
	// Commands are what the person runs today to decide; none for a question,
	// which Answer marks.
	Commands []string
	Answer   bool
}

// PersonBoard places every open card and every open work of the project.
func PersonBoard(repoDir, projDir string) ([]BoardCard, error) {
	b, features, err := loadBoard(repoDir, projDir)
	if err != nil {
		return nil, err
	}
	turns := PersonTurns(repoDir, projDir, features, b.events)
	var out []BoardCard
	for _, f := range features {
		if closedState(f.State) {
			continue
		}
		var turn *Turn
		if t, ok := turns[f.ID]; ok {
			turn = &t
		}
		out = append(out, b.place(f, turn))
	}
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	for _, w := range works {
		// The auto work of a start is the card's own activity, not a second card.
		if w.State == domain.WorkActive && !w.Auto {
			out = append(out, workCard(w))
		}
	}
	return out, nil
}

// BoardCardOf is the card id alone, closed or open, with its step read.
func BoardCardOf(repoDir, projDir, id string) (BoardCard, error) {
	id = domain.CanonicalID(id)
	missing := fmt.Errorf("%s is %w", id, ErrNotACard)
	if strings.HasPrefix(id, "W-") {
		w, err := store.LoadWork(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return BoardCard{}, missing
		}
		if err != nil {
			return BoardCard{}, err
		}
		return workCard(w), nil
	}
	if !domain.IsFeatureID(id) {
		return BoardCard{}, missing
	}
	b, _, err := loadBoard(repoDir, projDir)
	if err != nil {
		return BoardCard{}, err
	}
	f, ok := b.cards[id]
	if !ok {
		return BoardCard{}, missing
	}
	if closedState(f.State) {
		return BoardCard{ID: f.ID, Title: f.Title, State: string(f.State)}, nil
	}
	c := b.place(f, PersonTurn(repoDir, projDir, id))
	if c.Why != "" {
		return c, nil
	}
	s, err := NextStep(repoDir, projDir, id)
	c.Why = s.Step
	return c, err
}

func loadBoard(repoDir, projDir string) (turnBoard, []store.Feature, error) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return turnBoard{}, nil, err
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return turnBoard{}, nil, err
	}
	b := turnBoard{repoDir, projDir, projectGates(projDir).ApproveGate(), map[string]store.Feature{}, events}
	for _, f := range features {
		b.cards[f.ID] = f
	}
	return b, features, nil
}

func closedState(s domain.FeatureState) bool {
	return s == domain.StateDone || s == domain.StateRejected || s == domain.StateSuperseded
}

func workCard(w store.Work) BoardCard {
	c := BoardCard{ID: w.ID, Title: w.Title, State: string(w.State)}
	if w.State == domain.WorkActive {
		c.Group = BoardInProgress
	}
	return c
}

// place puts the open card f, whose turn is turn, in its group.
func (b turnBoard) place(f store.Feature, turn *Turn) BoardCard {
	c := BoardCard{ID: f.ID, Title: f.Title, State: string(f.State)}
	if by, state := b.holder(f); state != "" {
		c.Group, c.Why = BoardOnHold, holdReason(f, by, state)
		return c
	}
	if turn != nil {
		c.Group, c.Why, c.Commands, c.Answer = BoardYourTurn, turn.Reason, turn.Commands, turn.Case == TurnAnswer
		if turn.Screen.Code == turnTracker {
			c.Commands = nil // the move is on the tracker, which the reason names
		}
		return c
	}
	s, err := b.step(f)
	if err != nil {
		// One card next <id> cannot read does not take the board down: it stays
		// where its state puts it, as PersonTurns leaves it out.
		s = Step{Step: "its next step cannot be read: cerne next " + f.ID}
	}
	switch {
	case s.Actor == ActorHuman:
		c.Group, c.Why, c.Commands = BoardYourTurn, s.Step, b.decide(f)
		return c
	case s.MergeURL != "":
		c.Group, c.Why, c.MR = BoardYourTurn, "merge the PR: its merge is the acceptance", s.MergeURL
		return c
	}
	switch f.State {
	case domain.StateApproved:
		c.Group = BoardReady
	case domain.StateCandidate:
		c.Group = BoardWriting
	default:
		c.Group = BoardInProgress
	}
	c.Why = s.Step
	return c
}

// step is NextStep for the states where it can name a person or a merge: a
// card in development, or approved with a spec that did not change, is always
// the agent's there, and reading it costs the complete's or the start's checks.
func (b turnBoard) step(f store.Feature) (Step, error) {
	switch f.State {
	case domain.StateInDevelopment:
		return Step{}, nil
	case domain.StateApproved:
		if stale, _, _ := lint.SpecChangedAfterApproval(b.repoDir, f); !stale {
			return Step{}, nil
		}
	}
	return NextStep(b.repoDir, b.projDir, f.ID)
}

// decide is what a person runs on the card next <id> gives them.
func (b turnBoard) decide(f store.Feature) []string {
	switch f.State {
	case domain.StateImplemented:
		return []string{"cerne feature accept " + f.ID}
	case domain.StateCandidate:
		if p := ApprovalCarrier(b.repoDir, f); p != "" {
			return []string{"cerne feature approve " + p}
		}
	}
	return []string{"cerne feature approve " + f.ID}
}

// holdReason is why f waits, by the hold of by, which is f or a card above it.
func holdReason(f, by store.Feature, state string) string {
	why := "never released"
	if state == HoldMarked {
		why = MarkReason(by)
		if by.Hold.Until != "" {
			why += " (until " + by.Hold.Until + ")"
		}
	}
	if by.ID != f.ID {
		why = "waits for " + by.ID + ": " + why
	}
	return why
}
