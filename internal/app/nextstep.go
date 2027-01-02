package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/materialize"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Actors of a next step (F-0371): who has to move. ActorNone is a terminal
// feature: nobody does.
const (
	ActorAgent = "agent"
	ActorHuman = "human"
	ActorNone  = "none"
)

// CostRoots are the Claude Code config dirs the cost precheck reads
// transcripts from; a test points it at a fixture.
var CostRoots = cost.ClaudeRoots

// CopilotCostRoots are the Copilot home dirs the same reads take the Copilot
// session logs from (F-0629); a test points it at a fixture.
var CopilotCostRoots = cost.CopilotRoots

// CodexCostRoots are the Codex home dirs the same reads take the rollouts from
// (F-0669); a test points it at a fixture.
var CodexCostRoots = cost.CodexRoots

// Step is the one next step of a feature: where it stands, who acts, what to
// do, and the exact command when the step is one. Command is empty when the
// step is an edit, a human wait, or there is none.
type Step struct {
	State   string `json:"state"`
	Actor   string `json:"actor"`
	Step    string `json:"step"`
	Command string `json:"command"`
	// Commands is every command an implemented feature still owes (Command is
	// the first); not part of the JSON contract.
	Commands []string `json:"-"`
	// BugApproval marks the step that gets a candidate bug approved (F-0789);
	// not part of the JSON contract.
	BugApproval bool `json:"-"`
	// CheckReason is why, on a step that is the independent check's (or
	// completing the report for one), and empty on a person's.
	CheckReason string `json:"-"`
	// CheckAfter is the end of an impediment step that announces the check
	// coming after it (B-0198), for a caller that cannot run it.
	CheckAfter string `json:"-"`
	// VoteRun is set on the three situations of the second vote (F-0802): the
	// commands a person is asked to run where an agent cannot act.
	VoteRun string `json:"-"`
	// Hold is the line of the card's wait mark, which next <id> fills (F-0811).
	Hold string `json:"hold,omitempty"`
	// Handoff is the line of the handoff the card waits for, filled the same way.
	Handoff string `json:"handoff,omitempty"`
	// Turn is why the card waits for a person while the step is the agent's,
	// which next <id> fills (F-0831).
	Turn *Turn `json:"turn,omitempty"`
	// Running is the check or read of the kind this step would start,
	// announced less than 1 h ago (F-0821); the step then says to wait.
	Running *RunningCheck `json:"running,omitempty"`
	// AwaitsMerge reports a step that waits for a person to merge the card's
	// PRs, which is the acceptance (F-0832); not part of the JSON contract.
	AwaitsMerge bool   `json:"-"`
	opens       string // the kind of agent this step says to start
}

// inline is the step with its command, on one line.
func (s Step) inline() string {
	if s.Command == "" {
		return s.Step
	}
	return s.Step + " (run: " + s.Command + ")"
}

// ImplementedOwes lists what an implemented feature still owes the agent
// (F-0371): the exact commands — the cost stamp when `cerne cost --stamp` would
// run (cost.PrecheckStamp, the command's own precheck), the delivery link when
// neither commit nor MR is recorded. "Nothing to stamp" and a session bound
// under a harness without a cost reader (B-0053) owe nothing: no command could
// pay them. A non-nil problem is a cost check that failed for any other reason
// (an unreadable ledger): it must show, never fall through to the human
// accept. Empty and nil means the feature waits on the accept. The project
// queue and NextStep share it. An epic owes no delivery link (F-0598).
func ImplementedOwes(repoDir string, f store.Feature, epic bool) (cmds []string, problem error) {
	if !cost.Stamped(repoDir, f.ID) {
		_, err := cost.PrecheckStamp(cost.Inputs{CacheDir: filepath.Dir(repoDir), RepoDir: repoDir, Roots: CostRoots(), CopilotRoots: CopilotCostRoots(), CodexRoots: CodexCostRoots()}, f.State, f.ID)
		switch {
		case err == nil:
			cmds = append(cmds, "cerne cost "+f.ID+" --stamp")
		case errors.Is(err, cost.ErrNothingToStamp), errors.Is(err, cost.ErrUnsupportedHarness):
			// nothing to stamp, or no cost reader for that harness: no debt the agent can pay (B-0053)
		default:
			problem = fmt.Errorf("cost check failed: %w", err)
		}
	}
	if cmd := DeliveryOwed(f, epic); cmd != "" {
		cmds = append(cmds, cmd)
	}
	return cmds, problem
}

// DeliveryOwed is the command that records a missing delivery link, or "" when
// a commit or MR is already on the card, or when it is an epic: its children
// carry the PRs, it has none of its own (F-0598). The complete's Next step and
// ImplementedOwes share it (B-0070), so the two never ask different things.
func DeliveryOwed(f store.Feature, epic bool) string {
	if epic || len(f.DeliveryMRs())+len(f.DeliveryCommits()) > 0 {
		return ""
	}
	return "cerne feature deliver " + f.ID + " --mr <url>"
}

// WaitDoneCommand is the wait that records the acceptance on the merge: the
// next step of a delivered card under the merge gate, and the line the
// complete prints, share it so they never diverge (F-0607).
func WaitDoneCommand(id string) string {
	return "cerne feature wait " + id + " --for done"
}

// DocRef names the file the agent edits: the materialized copy under .docs/
// as it is on disk (a title renamed since the pull keeps the old folder), else
// where the next pull puts it — never the backend path (B-0074).
func DocRef(projDir string, f store.Feature, name string) string {
	dir := filepath.Join(projDir, ".docs", "current", "features")
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			if e.IsDir() && (e.Name() == f.ID || strings.HasPrefix(e.Name(), f.ID+"-")) {
				return ".docs/current/features/" + e.Name() + "/" + name
			}
		}
	}
	return materialize.ProjectedDocPath(f.ID, f.Title, name)
}

// PullFirst is "run 'cerne pull', " while the .docs/ file at path (relative to
// projDir) is not on disk, "" once it is (F-0805): no text names a file the
// reader cannot open without saying how to get it.
func PullFirst(projDir, path string) string {
	if _, err := os.Stat(filepath.Join(projDir, filepath.FromSlash(path))); err == nil {
		return ""
	}
	return "run 'cerne pull', "
}

// PointAtCopies rewrites the "edit <path>" of EditDoc and EditAndClose in text
// for the checkout at projDir: f's folder as it is on disk, after 'cerne pull'
// where the copy is missing.
func PointAtCopies(projDir string, f store.Feature, text string) string {
	for _, name := range []string{"spec.md", "plan.md", "result.md"} {
		path := DocRef(projDir, f, name)
		text = strings.ReplaceAll(text, materialize.ProjectedDocPath(f.ID, f.Title, name), path)
		text = strings.ReplaceAll(text, "edit "+path, PullFirst(projDir, path)+"edit "+path)
	}
	return text
}

// EditDoc is how every refusal and Next step tells the user to change feature
// f's document filename: the .docs/ copy, then 'cerne
// push' — never the backend path, which the user does not edit (B-0074). The
// result of a card in development closes it instead (F-0770).
func EditDoc(f store.Feature, filename string) string {
	path := materialize.ProjectedDocPath(f.ID, f.Title, filename)
	if filename == "result.md" && f.State == domain.StateInDevelopment {
		return EditAndClose(f.ID, path)
	}
	return "edit " + path + newPlanHint(f.ID, filename) + " and run 'cerne push'"
}

// newPlanHint says how plan.md is created by hand: the approve writes none for
// a card that owed no plan, and the push refuses a new file with no cerne_id.
func newPlanHint(id, filename string) string {
	if filename != "plan.md" {
		return ""
	}
	return " (no such file? create it, opening with the lines '---', 'cerne_id: " + id + "' and '---')"
}

// EditAndClose says to edit the result at path and close the card with it.
func EditAndClose(id, path string) string {
	return "edit " + path + " and run 'cerne feature complete " + id + " --file " + path + "'"
}

// NextStepTail is " — next: <step> (run: <command>)" for id, or "" when the
// step cannot be read: the end of the wait's line and of a card notice
// (F-0504), so the two never drift apart.
func NextStepTail(repoDir, projDir, id string) string {
	st, err := NextStep(repoDir, projDir, id)
	if err != nil {
		return ""
	}
	return " — next: " + st.inline()
}

// NextStep decides the next step of feature id by CALLING the checks the
// transitions run (ApproveReadiness, CheckStartNotStale, checkActionDocs,
// checkTaskBar, guardParallelStart, completeProblems, PrecheckStamp) — it copies none, so
// it never sends the agent to a command a gate refuses; the start's plan
// warning (F-0377) rides on its step. Read-only.
func NextStep(repoDir, projDir, id string) (Step, error) {
	given := id
	id = domain.CanonicalID(id)
	if !domain.IsFeatureID(id) {
		return Step{}, fmt.Errorf("%s is not a feature id (F-/E-/T-)", given)
	}
	f, err := store.LoadFeature(repoDir, id)
	if errors.Is(err, store.ErrNotFound) {
		return Step{}, fmt.Errorf("%s is not a feature in this project", given)
	}
	if err != nil {
		return Step{}, err
	}
	gates := projectGates(projDir)
	s := Step{State: string(f.State), Actor: ActorAgent}
	edit := func(msg, doc string) (Step, error) {
		s.Step = msg + " — edit " + DocRef(projDir, f, doc) + newPlanHint(id, doc) + " and run 'cerne push'"
		return s, nil
	}
	// A human act: with the project's gate set to auto it is the agent's, with the command.
	humanAct := func(gate, action, why string) (Step, error) {
		cmd := "cerne feature " + action + " " + id
		if gate == project.GateAuto {
			s.Step, s.Command = why, cmd
			return s, nil
		}
		s.Actor, s.Step = ActorHuman, why+": a human runs '"+cmd+"'"
		return s, nil
	}
	switch f.State {
	case domain.StateCandidate:
		return candidateStep(repoDir, projDir, f, s, edit, humanAct)
	case domain.StateApproved:
		if err := CheckStartNotStale(repoDir, f); err != nil {
			return staleStep(repoDir, projDir, f, s, humanAct)
		}
		docs, err := FeatureDocSet(repoDir, projDir, id)
		if err != nil {
			return Step{}, err
		}
		if err := checkActionDocs(f, domain.ActionStart, docs); err != nil {
			return edit("the start would refuse: "+errors.Unwrap(err).Error(), "plan.md")
		}
		if gates.GauntletEnabled() {
			if err := checkTaskBar(repoDir, f); err != nil {
				return edit("the start would refuse: "+err.Error(), "spec.md")
			}
		}
		if _, _, _, err := guardParallelStart(repoDir, projDir, id, false); err != nil {
			s.Step = "the start would refuse: " + err.Error()
			return s, nil
		}
		s.Step, s.Command = "start the implementation", "cerne feature start "+id
		if w := planBehindWarning(repoDir, f); w != "" {
			s.Step += " — " + w
		}
	case domain.StateInDevelopment:
		// A card sent back (F-0612): the human's request comes before "complete".
		if reason, rev, ok := SentBack(repoDir, f); ok {
			s.Step = fmt.Sprintf("the delivery was sent back for changes: %q — fix it in the same PR, then %s", reason, EditAndClose(id, DocRef(projDir, f, "result.md")))
			if rev > 0 {
				s.Command = fmt.Sprintf("cerne show %s --doc spec --rev %d", id, rev)
				s.Step += " (the delivered spec is revision " + strconv.Itoa(rev) + ")"
			}
			return s, nil
		}
		problems, err := completeProblems(repoDir, projDir, f, "", false)
		if err != nil {
			return Step{}, err
		}
		if len(problems) == 1 && errors.Is(problems[0], domain.ErrGateResultRequired) {
			s.Step = "the complete would refuse: " + domain.ErrGateResultRequired.Error() + " — " + EditAndClose(id, DocRef(projDir, f, "result.md"))
			return s, nil
		}
		if err := joinProblems(problems); err != nil {
			s.Step = "the complete would refuse: " + err.Error() // each already says what to edit (EditDoc)
			return s, nil
		}
		s.Step, s.Command = "complete the feature", "cerne feature complete "+id
		if gates.AcceptGate() == project.GateRisk { // read from the gate alone: no diff here (F-0516 crit. 11)
			s.Step += " — under the risk gate it is accepted on its own only if it touches no sensitive path or facet, its Gauntlet ended in a win and every criterion has a test; otherwise it waits for " + RiskHeldWait(repoDir, f)
		}
	case domain.StateImplemented:
		all, err := store.LoadAllFeatures(repoDir)
		if err != nil {
			return Step{}, err
		}
		epic := lint.IsEpic(id, all)
		cmds, problem := ImplementedOwes(repoDir, f, epic)
		mr, _ := lastDelivery(f)
		switch {
		case problem != nil:
			s.Step = problem.Error()
		case len(cmds) > 0:
			s.Step, s.Command, s.Commands = "finish the delivery: "+strings.Join(cmds, "; "), cmds[0], cmds
		// Under the merge gate (F-0488) the human acts on the forge; recording
		// the merge is the agent's. NextStep stays offline: --merged asks. A
		// card the risk gate held (F-0516) waits the same way. An epic has no PR
		// to merge: its accept stays the human's (F-0598).
		case gates.AcceptsOnMerge() && !epic && mr == "":
			s.Step = "link the delivery PR: under the " + gates.AcceptGate() + " gate its merge is the acceptance; for a delivery with no PR, a human runs 'cerne feature accept " + id + "'"
			s.Command = "cerne feature deliver " + id + " --mr <url>"
		case gates.AcceptsOnMerge() && !epic && hooks.Unattended():
			s.AwaitsMerge, s.Step = true, "the human's merge of " + mr + " into the default branch is the acceptance: " + hooks.NoWait + "; after the merge run 'cerne feature accept " + id + " --merged'"
		case gates.AcceptsOnMerge() && !epic:
			s.Step = "the human's merge of " + mr + " into the default branch is the acceptance: leave '" + WaitDoneCommand(id) + "' " + hooks.InBackground() + ", it records the merge; if your harness does not wake you, run 'cerne feature accept " + id + " --merged' after the merge"
			s.Command, s.AwaitsMerge = WaitDoneCommand(id), true
		case epic:
			return humanAct(gates.AcceptGate(), "accept", "cost is in and an epic has no PR of its own")
		default:
			return humanAct(gates.AcceptGate(), "accept", "cost and delivery are in")
		}
	case domain.StateDone, domain.StateRejected, domain.StateSuperseded:
		s.Actor, s.Step = ActorNone, "no next step: the feature is "+string(f.State)
	default:
		return Step{}, fmt.Errorf("%w: %q on %s", domain.ErrUnknownState, f.State, id)
	}
	return s, nil
}

// staleStep is NextStep for an approval the spec moved past: the spec review
// renews it where it approves (F-0810), a person otherwise.
func staleStep(repoDir, projDir string, f store.Feature, s Step, humanAct func(gate, action, why string) (Step, error)) (Step, error) {
	st, err := staleNext(repoDir, projDir, f, s, humanAct)
	return waitRunning(repoDir, f, st), err
}

// staleNext is staleStep before what is already running.
func staleNext(repoDir, projDir string, f store.Feature, s Step, humanAct func(gate, action, why string) (Step, error)) (Step, error) {
	if st, ok, err := reviewStep(repoDir, projDir, f, s); err != nil || ok {
		return st, err
	}
	gate := projectGates(projDir).ApproveGate()
	if gate == project.GateReview && reviewKind(f.ID) { // only an impediment gets here
		r, err := ReadReviewState(repoDir, projDir, f)
		if err != nil {
			return s, err
		}
		for _, im := range r.Imps {
			s.Step = "the spec changed since approval; " + im.Code + ": " + im.Message
			if im.Code == ImpedimentOpenClarification {
				s.Actor = ActorHuman
			} else {
				s.Step += " (yours to fix)"
			}
			return s, nil
		}
	}
	return humanAct(gate, "approve", "the spec changed since approval: it needs a re-approval")
}

// trackerStep is the step of a mirrored card under the tracker gate (F-0567):
// the approval is a human's move on the tracker. False for any other card.
func trackerStep(projDir string, f store.Feature, s Step, why string) (Step, bool) {
	if f.Mirror == nil {
		return s, false
	}
	sts := approvedStatusesOf(projDir, f.Mirror.Tracker)
	if len(sts) == 0 {
		return s, false
	}
	s.Actor, s.Step = ActorHuman, fmt.Sprintf("%s: a human moves %s %s to one of its approved_statuses (%s), then 'cerne mirror sync' records the approval",
		why, f.Mirror.Tracker, f.Mirror.ID, strings.Join(sts, ", "))
	return s, true
}

// candidateStep is NextStep for a candidate; s, edit and humanAct are its own.
func candidateStep(repoDir, projDir string, f store.Feature, s Step, edit func(msg, doc string) (Step, error), humanAct func(gate, action, why string) (Step, error)) (Step, error) {
	st, err := candidateNext(repoDir, projDir, f, s, edit, humanAct)
	return waitRunning(repoDir, f, st), err
}

// candidateNext is candidateStep before what is already running.
func candidateNext(repoDir, projDir string, f store.Feature, s Step, edit func(msg, doc string) (Step, error), humanAct func(gate, action, why string) (Step, error)) (Step, error) {
	id, gates := f.ID, projectGates(projDir)
	if s.Step = ClosedParentWay(repoDir, f); s.Step != "" {
		return s, nil
	}
	if st, ok, err := reviewStep(repoDir, projDir, f, s); err != nil || ok {
		return st, err
	}
	route, why, err := RouteBug(repoDir, projDir, f)
	if err != nil {
		return Step{}, err
	}
	if vote, ok := voteStep(id, route, why); ok {
		return vote, nil
	}
	imps, err := ApproveReadiness(repoDir, projDir, id)
	if err != nil {
		return Step{}, err
	}
	var open []string
	for _, im := range imps {
		switch {
		// The check is the fresh reader (F-0785); under review reviewStep asks for the round (F-0810).
		case isSpecUnreviewed(im) && (route == BugRouteCheck || route == BugRouteComplete || reviewKind(id) && gates.ApproveGate() == project.GateReview):
		case im.Code == ImpedimentOpenClarification:
			open = append(open, im.Message)
		case im.Hard:
			st, err := edit(im.Code+": "+im.Message, "spec.md")
			return thenCheck(st, id, route), err
		default:
			s.Step = im.Code + ": " + im.Message + " (yours to fix)"
			if isSpecUnreviewed(im) {
				s.opens = KindSpecReview
			}
			return thenCheck(s, id, route), nil
		}
	}
	why = "the spec is ready"
	if len(open) > 0 {
		why += "; open clarifications: " + strings.Join(open, " | ")
	}
	if st, ok := taskParentStep(repoDir, projDir, f, s, why, len(open) > 0); ok {
		return st, nil
	}
	if st, ok := trackerStep(projDir, f, s, why); ok {
		return st, nil
	}
	return bugStep(repoDir, projDir, f, why, len(open) > 0, func() (Step, error) { return humanAct(gates.ApproveGate(), "approve", why) })
}
