package app

import (
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// cascadeFrom is the state a child leaves when a parent's action carries it.
var cascadeFrom = map[domain.Action]domain.FeatureState{
	domain.ActionApprove: domain.StateCandidate,
	domain.ActionAccept:  domain.StateImplemented,
}

// cascaded is the outcome of a parent's cascade (T-0007): the lines the
// caller prints and the children it moved, for their webhooks.
type cascaded struct {
	lines []string
	moved []store.Feature
}

// cascadeApprove carries a parent's approve to its direct candidate children
// (T-0007 crit. 1), inside the parent's critical section: each child the
// approve check passes (no impediment, the --check exit) is approved like a
// manual approve — the event with its bar and cascade_from, the approved spec
// kept, the plan scaffolded; every other candidate child stays, listed with
// its impediment codes. An actor the approve's human gate refuses takes no
// child along (crit. 2), and the outcome says so: the CLI refuses the parent
// first, and the UI calls the core with no gate of its own. A child an
// agent's act carries under the auto gate is marked like its parent (F-0515).
// A check decides one bug, so its approval carries no child (F-0789).
func cascadeApprove(repoDir, projDir, parentID string, gauntletOn bool, src actSource) (cascaded, error) {
	children, err := childrenOf(repoDir, parentID, func(c store.Feature) bool { return src != srcCheck && c.State == cascadeFrom[domain.ActionApprove] })
	if err != nil {
		return cascaded{}, err
	}
	gate := projectGates(projDir).ApproveGate()
	byReview := gate == project.GateReview && agentAct(src) // F-0810
	if !byReview && CheckHumanGate(gate) != nil {
		return keptByHumanGate(parentID, children), nil
	}
	var out cascaded
	if children, out.lines, err = keepHeld(repoDir, gate, children); err != nil {
		return out, err
	}
	rest, lines, err := holdForCheck(repoDir, projDir, children, agentAct(src))
	if err != nil {
		return out, err
	}
	out.lines = append(out.lines, lines...)
	for _, c := range rest {
		why, err := childWaits(repoDir, projDir, c, gauntletOn, byReview)
		if err != nil {
			return out, err
		}
		if why != "" {
			out.lines = append(out.lines, c.ID+" stays in candidate: "+why)
			continue
		}
		if err := approveChild(repoDir, projDir, parentID, &c, gauntletOn, src); err != nil {
			return out, err
		}
		out.moved = append(out.moved, c)
		out.lines = append(out.lines, fmt.Sprintf("%s: %s → %s along with %s", c.ID, cascadeFrom[domain.ActionApprove], c.State, parentID))
	}
	return out, nil
}

// keepHeld keeps out of an approval of an epic the children on hold, whoever
// approves it, with a line for each (F-0810).
func keepHeld(repoDir, gate string, children []store.Feature) (rest []store.Feature, lines []string, err error) {
	for _, c := range children {
		by, state, err := heldBy(repoDir, gate, c)
		if err != nil {
			return nil, nil, err
		}
		if by == "" {
			rest = append(rest, c)
			continue
		}
		lines = append(lines, c.ID+" stays in candidate: "+holdLine(c.ID, by, state))
	}
	return rest, lines, nil
}

// childWaits says why candidate child c stays behind its parent's approval, ""
// when it rides: under the spec review a feature or epic child meets the
// conditions itself, and a bug waits for a person (F-0810).
func childWaits(repoDir, projDir string, c store.Feature, gauntletOn, byReview bool) (string, error) {
	switch {
	case byReview && reviewKind(c.ID):
		s, err := ReadReviewState(repoDir, projDir, c)
		if err != nil {
			return "", err
		}
		return strings.Join(MissingLines(s.Missing(c.ID)), "; "), nil
	case byReview && domain.IsBugID(c.ID):
		return "a person approves it: 'cerne feature approve " + c.ID + "'", nil
	}
	imps, err := gatedReadiness(repoDir, projDir, c.ID, gauntletOn)
	if err != nil || len(imps) == 0 {
		return "", err
	}
	var codes []string
	for _, im := range imps {
		codes = append(codes, im.Code)
	}
	return fmt.Sprintf("%s — details: 'cerne feature approve %s --check'", strings.Join(codes, ", "), c.ID), nil
}

// approveChild approves c along with its parent, like a manual approve: the
// event with its bar, the approved spec kept, the plan scaffolded.
func approveChild(repoDir, projDir, parentID string, c *store.Feature, gauntletOn bool, src actSource) error {
	payload := map[string]string{"cascade_from": parentID}
	markApproval(repoDir, c, projectGates(projDir).ApproveGate(), src, nil)
	if err := releaseHold(repoDir, c); err != nil {
		return err
	}
	payload = markVia(payload, domain.ActionApprove, *c)
	if !gauntletOn {
		payload["gauntlet"] = "off"
	}
	if err := addAcceptedBar(repoDir, c.ID, payload); err != nil {
		return err
	}
	if err := moveChild(repoDir, c, domain.ActionApprove, payload, EventActor()); err != nil {
		return err
	}
	return writeApprovalDocs(repoDir, projDir, c.ID, c.Title)
}

// addAcceptedBar puts on the approve event of id the bar and the judge
// question it accepts.
func addAcceptedBar(repoDir, id string, payload map[string]string) error {
	bar, err := AcceptedBar(repoDir, id)
	if err != nil || bar == "" {
		return err
	}
	payload["bar"] = bar
	q, _, err := AcceptedJudgeQuestion(repoDir, id)
	if err == nil && q != "" {
		payload["judge_question"] = q
	}
	return err
}

// cascadeAccept carries a parent's accept to its implemented tasks (T-0007
// crit. 3), inside the parent's critical section: a task never had a gate of
// its own, so the human who accepts the parent accepts it — its event carries
// cascade_from, and its pendings and ideas follow it like a manual accept.
// An F- child had its own approve and keeps its own accept; an actor the
// accept's human gate refuses takes no task along. An accept on merge (m,
// F-0488) is the human's whoever records it: the tasks ride it, marked alike.
// The parent's accepted_via marks its tasks too: auto (F-0515); under risk
// (F-0516) only the tasks the gate accepts on their own measurements ride.
func cascadeAccept(repoDir, projDir, ref string, parent store.Feature, m *mergeAccept, risk *RiskAssessment) (cascaded, error) {
	parentID, via := parent.ID, parent.AcceptedVia
	children, err := childrenOf(repoDir, parentID, func(c store.Feature) bool { return isTask(c.ID) && c.State == cascadeFrom[domain.ActionAccept] })
	if err != nil {
		return cascaded{}, err
	}
	if m == nil && via != project.GateRisk && CheckHumanGate(projectGates(projDir).AcceptGate()) != nil {
		return keptByHumanGate(parentID, children), nil
	}
	var out cascaded
	for _, c := range children {
		payload, actor := map[string]string{"cascade_from": parentID}, EventActor()
		if m != nil {
			payload, actor = m.payload(), mergeActor
			payload["cascade_from"] = parentID
			c.AcceptedVia = "merge"
		}
		payload["gauntlet_round"] = gauntletRoundOf(repoDir, c) // F-0516: a later revert reads it
		if m == nil && via == project.GateAuto {
			payload["via"] = via
			c.AcceptedVia = via
		}
		// A risk accept is earned per card (F-0516): each task is measured on
		// its own, and one the gate holds waits for the human merge, with its
		// measurements on an event of its own.
		if m == nil && via == project.GateRisk {
			ra, measured := risk.taskReading(c.ID) // read once by the parent's complete
			if !measured {
				ra = assessRiskAt(repoDir, projDir, ref, c)
			}
			// The parent's check held the card for any task that does not
			// ride (F-0518): the same rule here, so no task is left behind.
			if !ra.rides() {
				held := ra.payload()
				held["cascade_from"] = parentID
				c.HeldRisk = ra.Held() // F-0521: its own reasons, with its event
				if err := store.SaveFeature(repoDir, c); err != nil {
					return out, err
				}
				if err := store.AppendEvent(repoDir, domain.NewEvent(c.ID, "feature.risk_held", held, EventActor())); err != nil {
					return out, err
				}
				out.lines = append(out.lines, fmt.Sprintf("%s stays %s, not carried along with %s: the risk gate holds it — %s", c.ID, c.State, parentID, strings.Join(ra.Held(), "; ")))
				continue
			}
			maps.Copy(payload, ra.payload())
			payload["risk"], payload["via"] = "low", via // it rode the parent's accept as low risk
			c.AcceptedVia, c.AcceptedRisk = via, ra.Summary()
			c.HeldRisk = nil // F-0521: this reading lets it ride
		}
		if err := moveChild(repoDir, &c, domain.ActionAccept, payload, actor); err != nil {
			return out, err
		}
		out.moved = append(out.moved, c)
		out.lines = append(out.lines, fmt.Sprintf("%s: %s → %s along with %s", c.ID, cascadeFrom[domain.ActionAccept], c.State, parentID))
		pendings, err := movePaidPendings(repoDir, c, "")
		if err != nil {
			return out, err
		}
		ideas, err := moveLinkedIdeas(repoDir, c, "")
		if err != nil {
			return out, err
		}
		out.lines = append(append(out.lines, pendings...), ideas...)
	}
	return out, nil
}

// childBarOutcome is a child's bar and Gauntlet outcome for the epic's
// closing roster (T-0007 crit. 7): " — <bar line> — Rodada 1: derrota;
// Rodada 2: vitória", in the documentation language; the rounds are left out
// when its result records none (an exempt or inherited bar), the bar when its
// spec declares none. Unreadable documents read as empty.
func childBarOutcome(repoDir, id string) string {
	var b strings.Builder
	spec, _ := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if bar, err := doccheck.SpecBar(spec); err == nil {
		b.WriteString(" — " + bar)
	}
	result, _ := os.ReadFile(FeatureDocPath(repoDir, id, "result.md"))
	l := store.DocsLanguage(repoDir)
	words := map[string]doclang.Term{"win": doclang.Win, "loss": doclang.Loss, "tie": doclang.Tie}
	var rounds []string
	for _, r := range lint.GauntletRoundList(result) {
		if r.N > 0 && r.Outcome != "" {
			rounds = append(rounds, fmt.Sprintf("%s %d: %s", doclang.Display(doclang.Round, l), r.N, doclang.Display(words[r.Outcome], l)))
		}
	}
	if len(rounds) > 0 {
		b.WriteString(" — " + strings.Join(rounds, "; "))
	}
	return b.String()
}

// childrenOf is parentID's direct children that keep accepts, sorted by id.
func childrenOf(repoDir, parentID string, keep func(store.Feature) bool) ([]store.Feature, error) {
	all, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	var out []store.Feature
	for _, c := range store.ChildrenByParent(all)[parentID] {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out, nil
}

// keptByHumanGate is the cascade of an actor the human gate refuses: no child
// carried and, when some child would have been, the line saying why — the UI
// started from an agent session reaches the core with that actor.
func keptByHumanGate(parentID string, waiting []store.Feature) cascaded {
	if len(waiting) == 0 {
		return cascaded{}
	}
	ids := make([]string, len(waiting))
	for i, c := range waiting {
		ids[i] = c.ID
	}
	return cascaded{lines: []string{fmt.Sprintf("children not carried along with %s: the human gate refuses this actor (CERNE_ACTOR=agent) — %s stay as they are, for a human to move", parentID, strings.Join(ids, ", "))}}
}

// moveChild applies action to child c through the FSM, persists it and
// appends its lifecycle event.
func moveChild(repoDir string, c *store.Feature, action domain.Action, payload map[string]string, actor string) error {
	to, err := domain.Transition(c.State, action)
	if err != nil {
		return err
	}
	c.State = to
	c.UpdatedAt = time.Now().UTC()
	if endsCard(to) {
		if err := endHold(repoDir, c); err != nil {
			return err
		}
	}
	if err := store.SaveFeature(repoDir, *c); err != nil {
		return err
	}
	return store.AppendEvent(repoDir, domain.NewEvent(c.ID, eventTypes[action], payload, actor))
}
