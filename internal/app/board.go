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
	// Why is the reason of the turn or of the wait.
	Why string
	// MRs are the PRs whose merge, all of them, is the person's turn.
	MRs []string
	// Commands are what the person runs today to decide; none for a question,
	// which Answer marks, and where Why says another way.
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

// BoardCardOf is the card id alone, closed or open.
func BoardCardOf(repoDir, projDir, id string) (BoardCard, error) {
	if spoken, ok := domain.SpokenCardID(id); ok {
		id = spoken
	}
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
	return b.place(f, PersonTurn(repoDir, projDir, id)), nil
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
		c.Group, c.Why = BoardInProgress, whyInProgress
	}
	return c
}

const whyInProgress = "it is in progress"

// place puts the open card f, whose turn is turn, in its group.
func (b turnBoard) place(f store.Feature, turn *Turn) BoardCard {
	c := BoardCard{ID: f.ID, Title: f.Title, State: string(f.State)}
	// A hold above f keeps it from starting; what started goes on, and a
	// delivered card waits for its merge (next <id> says the same).
	started := f.State != domain.StateCandidate && f.State != domain.StateApproved
	if by, state := b.holder(f); state != "" && (by.ID == f.ID || !started) {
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
		c.Group, c.Commands = BoardYourTurn, b.decide(f)
		c.Why, _, _ = strings.Cut(s.Step, ": a human runs '") // Commands say it
		if a := b.approved(f); a.State == domain.StateCandidate && b.unfinished(a) {
			c.Why, c.Commands = c.Why+"; the approval waits for the agent to finish "+a.ID, nil
		}
		return c
	case s.AwaitsMerge:
		c.Group, c.Why, c.MRs = BoardYourTurn, "merge the PR: its merge is the acceptance", f.DeliveryMRs()
		if len(c.MRs) > 1 {
			c.Why = fmt.Sprintf("merge the PRs: the acceptance needs all %d merged", len(c.MRs))
		}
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
// the agent's there, and reading it costs the complete's or the start's checks,
// whose answer is a page of commands for the agent.
func (b turnBoard) step(f store.Feature) (Step, error) {
	switch f.State {
	case domain.StateInDevelopment:
		return Step{Step: whyInProgress}, nil
	case domain.StateApproved:
		if stale, _, _ := lint.SpecChangedAfterApproval(b.repoDir, f); !stale {
			return Step{Step: "approved, it waits for an agent to start it"}, nil
		}
	}
	return NextStep(b.repoDir, b.projDir, f.ID)
}

// decide is what a person runs on the card next <id> gives them; none when the
// move is on a tracker, which the step names.
func (b turnBoard) decide(f store.Feature) []string {
	if f.State == domain.StateImplemented {
		return []string{"cerne feature accept " + f.ID}
	}
	f = b.approved(f)
	if _, tracked := trackerStep(b.projDir, f, Step{}, ""); tracked && f.State == domain.StateCandidate {
		return nil
	}
	return []string{"cerne feature approve " + f.ID}
}

// approved is the card whose approve opens f: f itself or the parent that takes
// it along.
func (b turnBoard) approved(f store.Feature) store.Feature {
	if p, ok := b.cards[ApprovalCarrier(b.repoDir, f)]; ok {
		return p
	}
	return f
}

// unfinished reports a candidate whose approve would refuse for what the agent
// still has to write: next <id> names the person first where the origin of the
// card is not human.
func (b turnBoard) unfinished(f store.Feature) bool {
	imps, err := approveReadiness(b.repoDir, f.ID, projectGates(b.projDir).GauntletEnabled())
	return err == nil && len(openQuestions(imps)) < len(imps)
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
