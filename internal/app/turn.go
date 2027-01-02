package app

import (
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Whose turn a card is (F-0831): one answer for the queue and the screens. It
// follows cerne next <id>, from events already read.

// The cases of a Turn.
const (
	TurnApprove = "approve"
	TurnAnswer  = "answer"
)

// Turn is why a card waits for a person: to approve it, or to answer a
// question of its spec.
type Turn struct {
	Case   string `json:"case"`
	Reason string `json:"reason"`
	// Commands is what the person runs, as next <id> gives it; none while the
	// card waits for an answer.
	Commands []string `json:"commands,omitempty"`
	// Screen is the same turn as the screens word it.
	Screen TurnScreen `json:"-"`
}

// TurnScreen is a turn in the words of no language: a code the screen has a
// label for, with what an agent wrote kept apart as data.
type TurnScreen struct {
	Case string `json:"case"`
	// Code is "question", or why the approval is a person's: the code of the
	// review's condition, ready, tracker, bug-disputed or approval-undone.
	Code  string `json:"code"`
	Stale bool   `json:"stale,omitempty"` // the spec changed since approval
	// Questions are the open ones of the spec.
	Questions []string `json:"questions,omitempty"`
	// Statuses are those the issue of a tracker card takes to be approved.
	Statuses []string `json:"statuses,omitempty"`
	// Critic is set when the critic's answers leave the approval to a person.
	Critic *CriticAnswers `json:"critic,omitempty"`
}

// The codes of a Turn that no condition of the review has.
const (
	turnQuestion       = "question"
	turnReady          = "ready"
	turnTracker        = "tracker"
	turnBugDisputed    = "bug-disputed"
	turnApprovalUndone = "approval-undone"
)

// Text is the line the queue prints for t.
func (t Turn) Text() string {
	what := "approval"
	if t.Case == TurnAnswer {
		what = "answer"
	}
	return "Waiting for your " + what + ": " + t.Reason
}

// PersonTurn is the turn of card id alone; nil when it has none, or it cannot
// be read.
func PersonTurn(repoDir, projDir, id string) *Turn {
	// The card and those above it: the rest of the board does not change its turn.
	var features []store.Feature
	seen := map[string]bool{}
	for at := id; at != "" && !seen[at]; {
		f, err := store.LoadFeature(repoDir, at)
		if err != nil {
			break
		}
		features, seen[at], at = append(features, f), true, f.Parent
	}
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil
	}
	if t, ok := PersonTurns(repoDir, projDir, features, events)[id]; ok {
		return &t
	}
	return nil
}

// PersonTurns is, by card id, the cards of features whose next move is a
// person's. It does not read the event log: a card it cannot read is left out.
func PersonTurns(repoDir, projDir string, features []store.Feature, events []domain.Event) map[string]Turn {
	board := turnBoard{repoDir, projDir, projectGates(projDir).ApproveGate(), map[string]store.Feature{}, events}
	for _, f := range features {
		board.cards[f.ID] = f
	}
	out := map[string]Turn{}
	for _, f := range features {
		if t, ok := board.turn(f); ok {
			out[f.ID] = t
		}
	}
	return out
}

type turnBoard struct {
	repoDir, projDir, gate string
	cards                  map[string]store.Feature
	events                 []domain.Event
}

// holder is the card whose hold keeps f waiting, f itself or one above it, and
// what it says; "" when none does.
func (b turnBoard) holder(f store.Feature) (store.Feature, string) {
	seen := map[string]bool{}
	for ok := true; ok && !seen[f.ID]; f, ok = b.cards[f.Parent] {
		if state := QueueHold(b.gate, f); state != "" {
			return f, state
		}
		seen[f.ID] = true
	}
	return store.Feature{}, ""
}

// waiting reports a card on hold, itself or a card above it, or one that does
// not say.
func (b turnBoard) waiting(f store.Feature) bool {
	_, state := b.holder(f)
	return state != ""
}

func (b turnBoard) turn(f store.Feature) (Turn, bool) {
	stale, _, _ := lint.SpecChangedAfterApproval(b.repoDir, f)
	if f.State != domain.StateCandidate && !stale || b.waiting(f) ||
		ApprovalCarrier(b.repoDir, f) != "" || ClosedParentWay(b.repoDir, f) != "" {
		return Turn{}, false
	}
	imps, err := approveReadiness(b.repoDir, f.ID, projectGates(b.projDir).GauntletEnabled())
	if err != nil {
		return Turn{}, false
	}
	if questions := openQuestions(imps); len(imps) > 0 {
		if len(questions) < len(imps) {
			return Turn{}, false // the agent's to fix
		}
		return Turn{Case: TurnAnswer, Reason: strings.Join(questions, " | "),
			Screen: TurnScreen{Case: TurnAnswer, Code: turnQuestion, Questions: questions}}, true
	}
	// Under review next <id> gives a person's card to them with or without the
	// required round; elsewhere it gives the agent the critic first.
	if b.gate != project.GateReview || !reviewKind(f.ID) {
		if _, owes, err := owesReview(b.repoDir, b.projDir, f.ID); err != nil || owes {
			return Turn{}, false
		}
	}
	t := b.approval(f, stale)
	t.Case, t.Screen.Case, t.Screen.Stale = TurnApprove, TurnApprove, stale
	return t, t.Reason != ""
}

func openQuestions(imps []ApproveImpediment) []string {
	var out []string
	for _, im := range imps {
		if im.Code == ImpedimentOpenClarification {
			out = append(out, im.Message)
		}
	}
	return out
}

// approval is why the approval of f, which has no impediment, is a person's
// and what the person runs; no reason when it is the agent's.
func (b turnBoard) approval(f store.Feature, stale bool) Turn {
	person := func(code, why string, commands ...string) Turn {
		if len(commands) == 0 {
			commands = []string{"cerne feature approve " + f.ID}
		}
		return Turn{Reason: why, Commands: commands, Screen: TurnScreen{Code: code}}
	}
	if b.gate == project.GateReview && reviewKind(f.ID) {
		s, err := reviewState(b.repoDir, b.projDir, f, b.events)
		if err != nil {
			return Turn{}
		}
		code, why := s.person()
		if why == "" {
			return Turn{}
		}
		if stale {
			why = "the spec changed since approval; " + why
		}
		t := person(code, why)
		t.Screen.Critic = s.critic
		return t
	}
	route, why := BugRouteNone, ""
	if !stale {
		var err error
		route, why, err = routeBug(b.repoDir, b.projDir, f, func() ([]map[string]string, error) { return checksIn(b.events, f.ID), nil })
		if err != nil || slices.Contains([]BugRoute{BugRouteCheck, BugRouteComplete, BugRouteSecondVote, BugRouteReject}, route) {
			return Turn{}
		}
		if route == BugRouteDisputed {
			return person(turnBugDisputed, why, "cerne feature approve "+f.ID, "cerne feature reject "+f.ID+` --reason "…"`)
		}
	}
	reason := "the spec is ready"
	if stale {
		reason = "the spec changed since approval"
	}
	// mirror sync records a candidate's approval only: a stale one takes approve.
	if s, ok := trackerStep(b.projDir, f, Step{}, reason); ok && !stale {
		t := person(turnTracker, s.Step, "cerne mirror sync")
		t.Screen.Statuses = approvedStatusesOf(b.projDir, f.Mirror.Tracker)
		return t
	}
	switch {
	case route == BugRouteTracker:
		return person(turnTracker, why)
	case route != BugRouteNone:
		return person(turnApprovalUndone, why)
	case b.gate == project.GateAuto:
		return Turn{}
	}
	return person(turnReady, reason)
}
