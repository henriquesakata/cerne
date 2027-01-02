package app

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The spec review as the approval, and the hold that keeps a card a candidate
// (F-0810). ReadReviewState is the one answer to "may the review approve this
// card?": the gate, the round, the release, the next step and the cascade ask
// it.

// ApprovedByReview is the approved_via of a card the spec review approved.
const ApprovedByReview = "review"

// What a candidate says about waiting (HoldState).
const (
	HoldMarked = "marked" // a person or an agent put it on hold
	HoldUnsaid = "unsaid" // it says nothing, so under review it waits
)

// maxChangeRounds is how many rounds asking for changes bring a person in.
const maxChangeRounds = 3

const eventHold = "feature.hold"

// ErrHold is the sentinel of a refused hold or release: nothing is written.
var ErrHold = errors.New("hold refused")

// errReviewHeld aborts an approval the review does not give.
var errReviewHeld = errors.New("the spec review does not approve")

// reviewKind reports a card the spec review approves: a feature or an epic.
func reviewKind(id string) bool {
	return domain.IsFeatureID(id) && !domain.IsBugID(id) && !domain.IsTaskID(id)
}

// HoldState says what candidate f says about waiting under gate, the resolved
// gates.approve: HoldMarked, HoldUnsaid or "". Only a candidate waits.
func HoldState(gate string, f store.Feature) string {
	switch {
	case f.State != domain.StateCandidate:
		return ""
	case f.Hold != nil && f.Hold.On:
		return HoldMarked
	case f.Hold == nil && gate == project.GateReview && reviewKind(f.ID):
		return HoldUnsaid
	}
	return ""
}

// HoldStates is HoldState of every waiting card of features, by id, under the
// key of projDir: what the screens draw (F-0810).
func HoldStates(projDir string, features []store.Feature) map[string]string {
	gate := projectGates(projDir).ApproveGate()
	out := map[string]string{}
	for _, f := range features {
		if s := HoldState(gate, f); s != "" {
			out[f.ID] = s
		}
	}
	return out
}

// heldBy is the card whose hold stops the approval of f, itself or a candidate
// above it, and what that card says; "" when none does.
func heldBy(repoDir, gate string, f store.Feature) (id, state string, err error) {
	seen := map[string]bool{}
	for {
		if s := HoldState(gate, f); s != "" {
			return f.ID, s, nil
		}
		if f.Parent == "" || seen[f.Parent] {
			return "", "", nil
		}
		seen[f.Parent] = true
		f, err = store.LoadFeature(repoDir, f.Parent)
		if errors.Is(err, store.ErrNotFound) {
			return "", "", nil
		}
		if err != nil {
			return "", "", err
		}
	}
}

// holdLine says why card id waits for the hold of by, and who lifts it.
func holdLine(id, by, state string) string {
	why := "it is on hold"
	switch {
	case by != id:
		why = by + " is on hold, which holds " + id
	case state == HoldUnsaid:
		why = "it says nothing about being on hold, so it waits to be released"
	}
	return why + ": a person releases it with 'cerne feature set " + by + " --hold off'"
}

// ReviewState is what the conditions of the spec review read of a card.
type ReviewState struct {
	HeldBy, Hold string // the card whose hold stops it, and what it says
	Agent        bool   // nobody asked for it: its origin is not human
	Requests     int    // rounds asking for changes since its last approval
	Imps         []ApproveImpediment
	// On the current text: a round approves, a round asks for changes, and the
	// latest of all rounds is one that approves it.
	Approve, Request, Latest bool
	// impact is why the critic's answers leave the approval to a person, and
	// answered that a round on the current text gave both (F-0831).
	impact   string
	critic   *CriticAnswers
	answered bool
	reading  string // what to say while a critic reads it (F-0821)
}

// ReadReviewState reads the conditions of card f, a candidate or a stale
// approval. spec-unreviewed is not one of its impediments: the rounds say it.
func ReadReviewState(repoDir, projDir string, f store.Feature) (ReviewState, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return ReviewState{}, err
	}
	s, err := reviewState(repoDir, projDir, f, events)
	if r := freshRun(repoDir, f, KindSpecReview); r != nil {
		s.reading = r.waitAsk() + ", then record it with '" + AnswerCommand(KindSpecReview, f.ID) + "'"
	}
	return s, err
}

// reviewState is ReadReviewState from events already read, without what is
// running: it does not read the log, so a board can ask it of every card.
func reviewState(repoDir, projDir string, f store.Feature, events []domain.Event) (ReviewState, error) {
	s := ReviewState{Agent: f.Origin != "human", Requests: changeRounds(events, f.ID)}
	var err error
	if s.HeldBy, s.Hold, err = heldBy(repoDir, projectGates(projDir).ApproveGate(), f); err != nil {
		return s, err
	}
	// spec-unreviewed is left out: the rounds say it.
	if s.Imps, err = approveReadiness(repoDir, f.ID, projectGates(projDir).GauntletEnabled()); err != nil {
		return s, err
	}
	rounds, err := agentRounds(repoDir, f.ID)
	if err != nil || len(rounds) == 0 {
		return s, err
	}
	current := func(r Round) bool { return r.stamped && !r.SpecChanged }
	on := func(verdict string) bool {
		return slices.ContainsFunc(rounds, func(r Round) bool { return current(r) && r.Verdict == verdict })
	}
	s.Approve, s.Request = on(ReviewApprove), on(ReviewRequestChanges)
	s.Latest = current(rounds[0]) && rounds[0].Verdict == ReviewApprove
	s.impact, s.critic, s.answered = impactOf(rounds)
	return s, nil
}

// agentRounds are the rounds of cerne spec review, newest first; the screen
// critics' have no verdict and do not count.
func agentRounds(repoDir, id string) ([]Round, error) {
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		return nil, err
	}
	return collectRounds(repoDir, id, string(spec), reviewPrefix+"*.md")
}

// approvingRound is the file of the latest round, when it approves.
func approvingRound(repoDir, id string) string {
	rounds, err := agentRounds(repoDir, id)
	if err != nil || len(rounds) == 0 || rounds[0].Verdict != ReviewApprove {
		return ""
	}
	return rounds[0].Name
}

// changeRounds counts the request-changes rounds of id after its last approval.
func changeRounds(evs []domain.Event, id string) int {
	var approved time.Time
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == eventTypes[domain.ActionApprove] && ev.At.After(approved) {
			approved = ev.At
		}
	}
	n := 0
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == eventSpecReviewed && ev.Payload["verdict"] == ReviewRequestChanges && ev.At.After(approved) {
			n++
		}
	}
	return n
}

// unanswered is the step of a text approved by a round with no answers: the
// agent's, with the spec untouched.
func unanswered(id string) string {
	return "the round that approves this text does not answer the two questions of approval by impact: " + AnnounceAsk(KindSpecReview, id) +
		", ask a fresh-context critic both and record the round again with '" + AnswerCommand(KindSpecReview, id) + "', spec untouched — whoever wrote the spec does not answer them"
}

// noRound and cannotReview are the two sentences every "run the critic" step
// and refusal share.
func noRound(id string) string {
	return "no spec review round on the current text approves it: " + AnnounceAsk(KindSpecReview, id) + ", then run a fresh-context spec critic (cerne guide \"spec review\") and record it with '" + AnswerCommand(KindSpecReview, id) + "'"
}

func cannotReview(id string) string {
	return "; if you cannot start another agent, ask a person to run 'cerne feature approve " + id + "' — never review your own spec"
}

// The codes of what only the spec review asks, next to the impediments of
// approve --check: the screens word a condition by its code.
const (
	missOnHold           = "on-hold"
	missAgentOrigin      = "agent-origin"
	missManyRequests     = "many-requests"
	missVerdictsDisagree = "verdicts-disagree"
	missChangesRequested = "changes-requested"
	missImpact           = "impact"
	missImpactUnanswered = "impact-unanswered"
)

// Missing lists every condition card id lacks for the review to approve it.
func (s ReviewState) Missing(id string) []ApproveImpediment {
	var out []ApproveImpediment
	add := func(code, message string) { out = append(out, ApproveImpediment{Code: code, Message: message}) }
	if s.HeldBy != "" {
		add(missOnHold, holdLine(id, s.HeldBy, s.Hold))
	}
	if s.Agent {
		add(missAgentOrigin, "its origin is not human: a person approves it")
	}
	if s.Requests >= maxChangeRounds {
		add(missManyRequests, fmt.Sprintf("%d rounds asked for changes since its last approval: a person approves it", s.Requests))
	}
	out = append(out, s.Imps...)
	switch {
	case s.impact != "":
		add(missImpact, "the critic approved this text and it waits for a person: "+s.impact+": a person approves it with 'cerne feature approve "+id+"'")
	case s.Latest && !s.Request && !s.answered:
		add(missImpactUnanswered, unanswered(id))
	}
	switch {
	case s.Approve && s.Request:
		add(missVerdictsDisagree, "one round on this text asked for changes and another approved it: a person approves it")
	case s.Request:
		again := ", then run the critic again (cerne guide \"spec review\"): " + AnnounceAsk(KindSpecReview, id)
		if s.reading != "" {
			again = "; " + s.reading
		}
		add(missChangesRequested, "a round on the current text asks for changes: fix the spec"+again)
	case !s.Latest:
		add(ImpedimentSpecUnreviewed, cmp.Or(s.reading, noRound(id)+cannotReview(id)))
	}
	return out
}

// MissingLines are the conditions as the terminal prints them: an impediment of
// approve --check with its code, what only the review asks as a sentence.
func MissingLines(missing []ApproveImpediment) []string {
	out := make([]string, len(missing))
	for i, im := range missing {
		switch out[i] = im.Message; im.Code {
		case missOnHold, missAgentOrigin, missManyRequests, missVerdictsDisagree, missChangesRequested, missImpact, missImpactUnanswered, ImpedimentSpecUnreviewed:
		default:
			out[i] = im.Code + ": " + im.Message
		}
	}
	return out
}

// awaitsApproval reports a card an approve would move: a candidate, or one
// whose approval went stale.
func awaitsApproval(repoDir string, f store.Feature) bool {
	if f.State == domain.StateCandidate {
		return true
	}
	stale, _, _ := lint.SpecChangedAfterApproval(repoDir, f)
	return stale
}

// ReviewDecides reports an approve of id that is an agent's under gates.approve
// = review, which the transition judges, not the human gate.
func ReviewDecides(projDir, id string) bool {
	return AgentEnv() && projectGates(projDir).ApproveGate() == project.GateReview && (reviewKind(id) || domain.IsTaskID(id))
}

// checkAgentApproval is what an agent's approve of f owes (F-0810): the
// conditions of the review, or at least no hold. Recording the text of an
// approval that has none is an approval of that text, so it owes them too.
// Under tracker the only approve that reaches here is the person's move on the
// issue.
func checkAgentApproval(repoDir, projDir string, f store.Feature) error {
	gate := projectGates(projDir).ApproveGate()
	unrecorded := gate == project.GateReview && ApprovalBaselineMissing(repoDir, f)
	if gate == project.GateTracker || !awaitsApproval(repoDir, f) && !unrecorded {
		return nil
	}
	var missing []string
	switch {
	case gate == project.GateReview && reviewKind(f.ID):
		s, err := ReadReviewState(repoDir, projDir, f)
		if err != nil {
			return err
		}
		missing = MissingLines(s.Missing(f.ID))
	default:
		by, state, err := heldBy(repoDir, gate, f)
		if err != nil {
			return err
		}
		if by != "" {
			missing = []string{holdLine(f.ID, by, state)}
		} else if gate == project.GateReview && domain.IsTaskID(f.ID) {
			if missing, err = taskMissing(repoDir, projDir, f); err != nil {
				return err
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("%w: an agent does not approve %s yet — missing:\n  - %s\n%s", ErrHumanGate, f.ID, strings.Join(missing, "\n  - "), strings.TrimPrefix(humanEscape, ". "))
}

// taskMissing is what keeps an agent from approving a task left behind: it is
// approved only as a candidate, under a parent already approved, with no
// impediment. No round covers a task, so renewing its approval is a person's.
func taskMissing(repoDir, projDir string, f store.Feature) ([]string, error) {
	if f.State != domain.StateCandidate {
		return []string{"it was approved with another text, or with none recorded: a person approves the one it has now"}, nil
	}
	p, err := store.LoadFeature(repoDir, f.Parent)
	if f.Parent == "" || errors.Is(err, store.ErrNotFound) {
		return []string{"it has no parent: a person approves it"}, nil
	}
	if err != nil {
		return nil, err
	}
	if p.State == domain.StateCandidate || !featureLive(p.State) && p.State != domain.StateImplemented && p.State != domain.StateDone {
		return []string{"its parent " + p.ID + " is " + string(p.State) + ", not approved"}, nil
	}
	imps, err := ApproveReadiness(repoDir, projDir, f.ID)
	var out []string
	for _, im := range slices.DeleteFunc(imps, isSpecUnreviewed) {
		out = append(out, im.Code+": "+im.Message)
	}
	return out, err
}

// retryConflict runs write again while another machine changes the card
// between its fetch and its push, so it is judged on the new tip.
func retryConflict(write func() error) error {
	var err error
	for range autoWorkRemintRounds {
		err = write()
		var conflict *ConflictError
		if !errors.As(err, &conflict) {
			break
		}
	}
	return err
}

// approveByReview is the approve transition with before run ahead of it, in
// its mutation; errReviewHeld leaves nothing written. before may change the
// copy of the card the conditions read.
func approveByReview(repoDir, projDir, id string, before func(*store.Feature) error) (TransitionOutcome, error) {
	return transitionFeature(nil, repoDir, projDir, id, domain.ActionApprove, "", "", nil, false, nil, srcReview, nil, "", nil, nil,
		func(f store.Feature) error {
			if !reviewKind(f.ID) || !awaitsApproval(repoDir, f) {
				return errReviewHeld
			}
			if err := before(&f); err != nil {
				return err
			}
			s, err := ReadReviewState(repoDir, projDir, f)
			if err == nil && len(s.Missing(f.ID)) > 0 {
				err = errReviewHeld
			}
			return err
		})
}

// cardExists is false for an id the tip does not have: the write path says so
// in its own words.
func cardExists(repoDir, id string) bool {
	_, err := store.LoadFeature(repoDir, id)
	return !errors.Is(err, store.ErrNotFound)
}

// stillMissing is what a write that did not approve card f reports; nil where
// the review does not decide it.
func stillMissing(repoDir, projDir string, f store.Feature) ([]ApproveImpediment, error) {
	if projectGates(projDir).ApproveGate() != project.GateReview || !reviewKind(f.ID) || !awaitsApproval(repoDir, f) {
		return nil, nil
	}
	s, err := ReadReviewState(repoDir, projDir, f)
	return s.Missing(f.ID), err
}

// HoldResult is what SetFeatureHold did: the card, and either the approval its
// release gave or what still misses for one.
type HoldResult struct {
	Feature  store.Feature
	Approved bool
	Missing  []ApproveImpediment
	Cascade  []string
}

// SetFeatureHold marks card id or releases it (crit. 5); the release of a
// candidate that meets the conditions of the review approves in the same write.
func SetFeatureHold(repoDir, projDir, id string, ask HoldAsk) (HoldResult, error) {
	id = domain.CanonicalID(id)
	on := ask.On
	ask.Quote = strings.TrimSpace(ask.Quote)
	var res HoldResult
	err := retryConflict(func() error {
		res = HoldResult{}
		if !on && projectGates(projDir).ApproveGate() == project.GateReview {
			out, err := approveByReview(repoDir, projDir, id, func(f *store.Feature) error {
				if f.State != domain.StateCandidate { // a release renews no approval (F-0811)
					return errReviewHeld
				}
				return writeHold(repoDir, f, ask)
			})
			if !errors.Is(err, errReviewHeld) && cardExists(repoDir, id) {
				res.Approved, res.Cascade = err == nil, out.Cascade
				return err
			}
		}
		return mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
			f, err := store.LoadFeature(repoDir, id)
			if errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("%w: %s not found in backend", store.ErrNotFound, id)
			}
			if err != nil {
				return "", err
			}
			if err := writeHold(repoDir, &f, ask); err != nil {
				return "", err
			}
			if err := store.SaveFeature(repoDir, f); err != nil {
				return "", err
			}
			if !on {
				if res.Missing, err = stillMissing(repoDir, projDir, f); err != nil {
					return "", err
				}
			}
			return fmt.Sprintf("cerne: hold %s %s", onOff(on), id), nil
		})
	})
	if err != nil {
		return HoldResult{}, err
	}
	res.Feature, err = store.LoadFeature(repoDir, id)
	return res, err
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// writeHold marks f or releases it, and appends the event; the caller saves the
// card. A mark on a linked candidate holds the tracker sync too.
func writeHold(repoDir string, f *store.Feature, ask HoldAsk) error {
	if !markable(f.State) {
		return fmt.Errorf("%w: %s is %s, and only a candidate, an approved card or one in development is marked or released", ErrHold, f.ID, f.State)
	}
	if err := ask.allowed(*f); err != nil {
		return err
	}
	h, err := ask.next(f.Hold)
	if err != nil {
		return err
	}
	event := h
	if !ask.On && f.Hold != nil && f.Hold.On { // the history keeps what the mark said
		event.Reason, event.Until = f.Hold.Reason, f.Hold.Until
	}
	f.Hold = &h
	f.ApprovalHeld = f.ApprovalHeld || ask.On && f.Mirror != nil && f.State == domain.StateCandidate
	return appendHold(repoDir, f.ID, event, ask.Quote)
}

// appendHold records on the card's history a mark put, changed or taken off.
func appendHold(repoDir, id string, h store.Hold, quote string) error {
	payload := map[string]string{"hold": onOff(h.On)}
	for k, v := range map[string]string{"reason": h.Reason, "until": h.Until, "on_behalf": quote} {
		if v != "" {
			payload[k] = v
		}
	}
	return store.AppendEvent(repoDir, domain.NewEvent(id, eventHold, payload, EventActor()))
}

// AskedWords are the person's words card id was asked with: the quote of its
// creation, or of the last correction of its origin.
func AskedWords(repoDir, id string) string {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return ""
	}
	words := ""
	for _, ev := range evs {
		if ev.EntityID == id && (ev.Type == "feature.created" || ev.Type == "feature.origin_corrected") {
			words = ev.Payload["on_behalf"]
		}
	}
	return words
}

// person is why the review of this state leaves the approval to a person, with
// the code of that condition; both "" when it does not.
func (s ReviewState) person() (code, why string) {
	switch {
	case s.Agent:
		return missAgentOrigin, "its origin is not human"
	case s.Requests >= maxChangeRounds:
		return missManyRequests, fmt.Sprintf("%d rounds asked for changes since its last approval", s.Requests)
	case len(s.Imps) > 0:
		return "", ""
	case s.Approve && s.Request:
		return missVerdictsDisagree, "one round on this text asked for changes and another approved it"
	case s.impact != "":
		return missImpact, s.impact
	}
	return "", ""
}

// reviewStep is the next step of a card that waits for its hold, and of one
// the spec review approves (crit. 10); ok false leaves today's step.
func reviewStep(repoDir, projDir string, f store.Feature, s Step) (Step, bool, error) {
	if domain.IsTaskID(f.ID) {
		return s, false, nil
	}
	gate := projectGates(projDir).ApproveGate()
	by, state, err := heldBy(repoDir, gate, f)
	if err != nil {
		return s, false, err
	}
	person := "a human runs 'cerne feature approve " + f.ID + "'"
	if by != "" {
		s.Actor, s.Step = ActorHuman, holdLine(f.ID, by, state)+" (an agent only with --on-behalf \"<the person's words>\", once they said so); meanwhile the spec, the tags and the capability can be completed"
		return s, true, nil
	}
	if gate != project.GateReview || !reviewKind(f.ID) {
		return s, false, nil
	}
	r, err := ReadReviewState(repoDir, projDir, f)
	if err != nil {
		return s, false, err
	}
	if _, why := r.person(); why != "" {
		s.Actor, s.Step = ActorHuman, why+": "+person
		return s, true, nil
	}
	s.Actor = ActorAgent
	switch {
	case len(r.Imps) > 0:
		return s, false, nil
	case r.Request:
		s.opens = KindSpecReview
		s.Step = "the critic asked for changes on this text: fix the spec (" + PointAtCopies(projDir, f, EditDoc(f, "spec.md")) + ") and run the critic again (cerne guide \"spec review\"): " + AnnounceAsk(KindSpecReview, f.ID) + cannotReview(f.ID)
	case !r.Latest:
		s.opens, s.Step = KindSpecReview, noRound(f.ID)+cannotReview(f.ID)
	case !r.answered:
		s.opens, s.Step = KindSpecReview, unanswered(f.ID)+cannotReview(f.ID)
	default:
		s.Step, s.Command = "the spec review approved this text: approve it", "cerne feature approve "+f.ID
	}
	return s, true, nil
}
