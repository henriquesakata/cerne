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
}

// Text is the line the queue prints for t.
func (t Turn) Text() string {
	what := "approval"
	if t.Case == TurnAnswer {
		what = "answer"
	}
	return "Waiting for your " + what + ": " + t.Reason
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

// waiting reports a card on hold, itself or a card above it, or one that does
// not say.
func (b turnBoard) waiting(f store.Feature) bool {
	seen := map[string]bool{}
	for ok := true; ok && !seen[f.ID]; f, ok = b.cards[f.Parent] {
		if QueueHold(b.gate, f) != "" {
			return true
		}
		seen[f.ID] = true
	}
	return false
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
		return Turn{Case: TurnAnswer, Reason: strings.Join(questions, " | ")}, true
	}
	// Under review next <id> gives a person's card to them with or without the
	// required round; elsewhere it gives the agent the critic first.
	if b.gate != project.GateReview || !reviewKind(f.ID) {
		if _, owes, err := owesReview(b.repoDir, b.projDir, f.ID); err != nil || owes {
			return Turn{}, false
		}
	}
	why, commands := b.approval(f, stale)
	return Turn{TurnApprove, why, commands}, why != ""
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
// and what the person runs; "" when it is the agent's.
func (b turnBoard) approval(f store.Feature, stale bool) (string, []string) {
	approve := []string{"cerne feature approve " + f.ID}
	if b.gate == project.GateReview && reviewKind(f.ID) {
		s, err := reviewState(b.repoDir, b.projDir, f, b.events)
		if err != nil {
			return "", nil
		}
		why := s.person()
		if stale && why != "" {
			why = "the spec changed since approval; " + why
		}
		return why, approve
	}
	route, why := BugRouteNone, ""
	if !stale {
		var err error
		route, why, err = routeBug(b.repoDir, b.projDir, f, func() ([]map[string]string, error) { return checksIn(b.events, f.ID), nil })
		if err != nil || slices.Contains([]BugRoute{BugRouteCheck, BugRouteComplete, BugRouteSecondVote, BugRouteReject}, route) {
			return "", nil
		}
		if route == BugRouteDisputed {
			return why, append(approve, "cerne feature reject "+f.ID+` --reason "…"`)
		}
	}
	reason := "the spec is ready"
	if stale {
		reason = "the spec changed since approval"
	}
	// mirror sync records a candidate's approval only: a stale one takes approve.
	if s, ok := trackerStep(b.projDir, f, Step{}, reason); ok && !stale {
		return s.Step, []string{"cerne mirror sync"}
	}
	switch {
	case route != BugRouteNone:
		return why, approve
	case b.gate == project.GateAuto:
		return "", nil
	}
	return reason, approve
}
