package app

import (
	"fmt"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// ApprovalCarrier is the parent whose approve takes candidate task f along
// (F-0804): its candidate parent. Empty for any other card, a task left behind
// by a parent already approved included: that one is approved alone. An
// unreadable parent reads as none, the card's own approve still works.
func ApprovalCarrier(repoDir string, f store.Feature) string {
	if !isTask(f.ID) || f.State != domain.StateCandidate {
		return ""
	}
	p, err := store.LoadFeature(repoDir, f.Parent)
	if err != nil || p.State != domain.StateCandidate {
		return ""
	}
	return p.ID
}

// ClosedParentWay is the way out for a candidate task whose parent was rejected
// or superseded: no approve opens it. Empty for any other card.
func ClosedParentWay(repoDir string, f store.Feature) string {
	if !isTask(f.ID) || f.State != domain.StateCandidate {
		return ""
	}
	p, err := store.LoadFeature(repoDir, f.Parent)
	if err != nil || (p.State != domain.StateRejected && p.State != domain.StateSuperseded) {
		return ""
	}
	return fmt.Sprintf("its parent %s is %s: end it with 'cerne feature reject %s --reason \"<why>\"', or move it under a live parent with 'cerne feature reparent %s <parent-id>'", p.ID, p.State, f.ID, f.ID)
}

// checkStartState refuses a start the card's state or approval does not allow:
// a candidate task, naming the way out (F-0804), and a stale approval (F-0318).
func checkStartState(repoDir string, f store.Feature) error {
	if isTask(f.ID) && f.State == domain.StateCandidate {
		way := ClosedParentWay(repoDir, f)
		if p := ApprovalCarrier(repoDir, f); p != "" {
			way = fmt.Sprintf("its parent %s is still a candidate: a person runs 'cerne feature approve %s', which approves %s along once its check passes", p, p, f.ID)
		}
		if way == "" {
			way = "it is still a candidate: a person approves it with 'cerne feature approve " + f.ID + "'"
		}
		return fmt.Errorf("%w: cannot start %s — %s", domain.ErrInvalidTransition, f.ID, way)
	}
	return CheckStartNotStale(repoDir, f)
}

// taskParentStep is the next step of a ready candidate task its parent decides
// (F-0804): the parent's approve, never the task's own. clarify: an open
// question, which the parent's approve leaves behind, so no command is given.
// False when the task is approved alone, and for any other card.
func taskParentStep(repoDir, projDir string, f store.Feature, s Step, why string, clarify bool) (Step, bool) {
	parent := ApprovalCarrier(repoDir, f)
	if parent == "" {
		return s, false
	}
	why += fmt.Sprintf("; the approve of %s takes %s along", parent, f.ID)
	if clarify {
		why = fmt.Sprintf("get the open clarifications of %s answered first ('cerne clarify list %s'): with one open, it stays behind when %s is approved", f.ID, f.ID, parent)
	}
	if p, err := store.LoadFeature(repoDir, parent); err == nil {
		if st, ok := trackerStep(projDir, p, s, why); ok {
			return st, true
		}
	}
	if projectGates(projDir).ApproveGate() == project.GateReview { // F-0810: the parent's own step
		if ps, err := NextStep(repoDir, projDir, parent); err == nil {
			s.Actor, s.Step, s.Command = ps.Actor, why+"; "+ps.Step, ps.Command
			return s, true
		}
	}
	cmd := "cerne feature approve " + parent
	if projectGates(projDir).ApproveGate() == project.GateAuto {
		if s.Step = why; !clarify {
			s.Command = cmd
		}
		return s, true
	}
	s.Actor, s.Step = ActorHuman, why+": a human runs '"+cmd+"'"
	return s, true
}
