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

// checkStartState refuses a start the card's state or approval does not allow:
// a candidate task, naming the approve that opens it (F-0804), and a stale
// approval (F-0318).
func checkStartState(repoDir string, f store.Feature) error {
	if isTask(f.ID) && f.State == domain.StateCandidate {
		way := "it is still a candidate: a person approves it with 'cerne feature approve " + f.ID + "'"
		if p := ApprovalCarrier(repoDir, f); p != "" {
			way = fmt.Sprintf("its parent %s is still a candidate: a person runs 'cerne feature approve %s', which approves %s along", p, p, f.ID)
		}
		return fmt.Errorf("%w: cannot start %s — %s", domain.ErrInvalidTransition, f.ID, way)
	}
	return CheckStartNotStale(repoDir, f)
}

// carriedStep is the next step of a ready candidate task under a candidate
// parent: the parent's approve, never its own (F-0804).
func carriedStep(s Step, gate, parent, id, why string) Step {
	cmd := "cerne feature approve " + parent
	why += fmt.Sprintf("; the approve of %s takes %s along", parent, id)
	if gate == project.GateAuto {
		s.Step, s.Command = why, cmd
		return s
	}
	s.Actor, s.Step = ActorHuman, why+": a human runs '"+cmd+"'"
	return s
}
