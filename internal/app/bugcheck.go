package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The independent check of a bug an agent found (F-0789): cerne records the
// verdict and approves; running the agent that checks is the caller's (D-0013).

const (
	// VerdictConfirmed is the one verdict that approves.
	VerdictConfirmed = "confirmed"
	verdictNotABug   = "not-a-bug"
	// VerdictUnsure asks for a better report.
	VerdictUnsure = "unsure"
	// ApprovedByCheck is the approved_via of a card the check approved.
	ApprovedByCheck = "check"

	eventBugChecked = "feature.bug_checked"
)

var (
	// ErrBugCheck is the sentinel of a refused bug check: nothing is written.
	ErrBugCheck = errors.New("bug check refused")
	// errCheckHeld is a confirmed that is recorded and does not approve.
	errCheckHeld = errors.New("the confirmed check does not approve")
)

// BugCheckOn resolves gates.bug_check for the project at projDir; a .cernerc
// that cannot be read is off, so the person stays.
func BugCheckOn(projDir string) bool {
	cfg, _, err := project.LoadConfig(projDir)
	return err == nil && cfg.Gates.BugCheckEnabled()
}

// BugRoute is who decides a candidate bug.
type BugRoute int

const (
	BugRouteNone     BugRoute = iota // not a candidate bug, or the key is off
	BugRouteCheck                    // the independent check
	BugRouteComplete                 // the check, after the report is completed
	BugRoutePerson                   // a person, by what already happened to it
	BugRouteTracker                  // the person who moves the linked issue
)

// trackerOwns reports that the approval of f is the move of its issue.
func trackerOwns(projDir string, f store.Feature) bool {
	return f.Mirror != nil && projectGates(projDir).ApproveGate() == project.GateTracker
}

// RouteBug says who decides candidate bug f and, past the plain check, why.
func RouteBug(repoDir, projDir string, f store.Feature) (BugRoute, string, error) {
	if !domain.IsBugID(f.ID) || f.State != domain.StateCandidate || !BugCheckOn(projDir) {
		return BugRouteNone, "", nil
	}
	if trackerOwns(projDir, f) {
		return BugRouteTracker, "moving the issue " + f.Mirror.ID + " is its approval", nil
	}
	if f.ApprovalUndone {
		return BugRoutePerson, "its approval was undone, so a person decides", nil
	}
	checks, err := bugChecks(repoDir, f.ID)
	if err != nil {
		return BugRouteNone, "", err
	}
	if slices.ContainsFunc(checks, func(p map[string]string) bool { return p["verdict"] == verdictNotABug }) {
		return BugRoutePerson, "an independent check answered not-a-bug, so a person decides", nil
	}
	// Any unsure of this report holds: a confirmed that was held after it does
	// not answer it.
	if len(checks) > 0 {
		digest, err := reportDigest(repoDir, f.ID)
		if err != nil {
			return BugRouteNone, "", err
		}
		if slices.ContainsFunc(checks, func(c map[string]string) bool { return c["verdict"] == VerdictUnsure && c["digest"] == digest }) {
			return BugRouteComplete, "a check was unsure and the report has not changed since", nil
		}
	}
	return BugRouteCheck, "", nil
}

// bugChecks are the payloads of bug id's checks, oldest first.
func bugChecks(repoDir, id string) ([]map[string]string, error) {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	var out []map[string]string
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == eventBugChecked {
			out = append(out, ev.Payload)
		}
	}
	return out, nil
}

// reportDigest is the fingerprint of the bug report, which is its spec.
func reportDigest(repoDir, id string) (string, error) {
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if err != nil {
		return "", err
	}
	return lint.SpecDigest(spec), nil
}

// BugCheck is what the checking agent brings.
type BugCheck struct{ Verdict, Source, Report string }

// BugCheckResult is what a recorded check did: the report file, and either the
// approval or, for a confirmed that does not approve, why not.
type BugCheckResult struct {
	File     string
	Approved bool
	Held     string
}

func (c BugCheck) validate(projDir string) error {
	switch {
	case !BugCheckOn(projDir):
		return fmt.Errorf("%w: gates.bug_check is off, so a person approves this bug", ErrBugCheck)
	case c.Verdict != VerdictConfirmed && c.Verdict != verdictNotABug && c.Verdict != VerdictUnsure:
		return fmt.Errorf("%w: --verdict takes one of confirmed, not-a-bug, unsure; got %q", ErrBugCheck, c.Verdict)
	case strings.TrimSpace(c.Report) == "":
		return fmt.Errorf("%w: the report is empty — pass it with --file or on stdin", ErrBugCheck)
	case c.Verdict == VerdictConfirmed && strings.TrimSpace(c.Source) == "":
		return fmt.Errorf("%w: a confirmed verdict needs --source, where the expected behavior is written", ErrBugCheck)
	}
	return nil
}

// VerifyBug records the check of bug id and, on a confirmed that may, approves
// it in the same backend commit. Both paths read the tip of origin first, so a
// check or a revert made on another machine is seen.
func VerifyBug(repoDir, projDir, id string, c BugCheck) (BugCheckResult, error) {
	id = domain.CanonicalID(id)
	if err := c.validate(projDir); err != nil {
		return BugCheckResult{}, err
	}
	// A check and an approval both write the card, so one that lands between the
	// other's fetch and push is a conflict: judge again on the new tip.
	var res BugCheckResult
	var err error
	for range autoWorkRemintRounds {
		res, err = verifyOnce(repoDir, projDir, id, c)
		var conflict *ConflictError
		if !errors.As(err, &conflict) {
			return res, err
		}
	}
	return res, fmt.Errorf("%w: %s kept changing while it was checked — run the command again: %w", ErrBugCheck, id, err)
}

func verifyOnce(repoDir, projDir, id string, c BugCheck) (BugCheckResult, error) {
	if c.Verdict == VerdictConfirmed {
		res, err := approveByCheck(repoDir, projDir, id, c)
		if !errors.Is(err, errCheckHeld) {
			return res, err
		}
	}
	return recordCheck(repoDir, projDir, id, c)
}

// approveByCheck is the approve transition with the report and its event
// written ahead of it, in its mutation.
func approveByCheck(repoDir, projDir, id string, c BugCheck) (BugCheckResult, error) {
	res := BugCheckResult{Approved: true}
	_, err := transitionFeature(nil, repoDir, projDir, id, domain.ActionApprove, "", "", nil, false, nil, srcCheck, nil, "", nil,
		func(f store.Feature) error {
			held, err := gateBugCheck(repoDir, projDir, f, c)
			if err != nil {
				return err
			}
			if held != "" {
				return errCheckHeld
			}
			res.File, err = writeBugCheck(repoDir, id, c)
			return err
		})
	if err != nil {
		return BugCheckResult{}, err
	}
	return res, nil
}

// recordCheck writes a check that approves nothing. It saves the card too:
// events union-merge, so without it an approval in flight would not see it.
func recordCheck(repoDir, projDir, id string, c BugCheck) (BugCheckResult, error) {
	var res BugCheckResult
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("%w: %s not found in backend", ErrBugCheck, id)
		}
		if err != nil {
			return "", err
		}
		held, err := gateBugCheck(repoDir, projDir, f, c)
		if err != nil {
			return "", err
		}
		if c.Verdict == VerdictConfirmed && held == "" {
			return "", fmt.Errorf("%w: %s changed while it was checked — run the command again", ErrBugCheck, id)
		}
		res.Held = held
		f.UpdatedAt = time.Now().UTC()
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		res.File, err = writeBugCheck(repoDir, id, c)
		return fmt.Sprintf("cerne: bug check %s: %s", id, c.Verdict), err
	})
	return res, err
}

// gateBugCheck refuses a check of f that must write nothing and, for a
// confirmed, says why it is only recorded.
func gateBugCheck(repoDir, projDir string, f store.Feature, c BugCheck) (held string, err error) {
	switch {
	case !domain.IsBugID(f.ID):
		return "", fmt.Errorf("%w: %s is not a bug", ErrBugCheck, f.ID)
	case f.State != domain.StateCandidate:
		return "", fmt.Errorf("%w: %s is %s, and only a candidate bug is checked", ErrBugCheck, f.ID, f.State)
	case trackerOwns(projDir, f):
		return "", fmt.Errorf("%w: %s is linked to %s and gates.approve is tracker, so moving the issue is its approval", ErrBugCheck, f.ID, f.Mirror.ID)
	case c.Verdict != VerdictConfirmed:
		return "", nil
	}
	imps, err := ApproveReadiness(repoDir, projDir, f.ID)
	if err != nil {
		return "", err
	}
	if len(imps) > 0 {
		var lines strings.Builder
		for _, im := range imps {
			fmt.Fprintf(&lines, "\n  - %s: %s", im.Code, im.Message)
		}
		return "", fmt.Errorf("%w: 'cerne feature approve %s --check' still lists:%s", ErrBugCheck, f.ID, lines.String())
	}
	route, why, err := RouteBug(repoDir, projDir, f)
	if err != nil || route == BugRouteCheck {
		return "", err
	}
	return why, nil
}

// writeBugCheck writes the report under the card's artifacts and the event
// that names it, into the clone.
func writeBugCheck(repoDir, id string, c BugCheck) (string, error) {
	digest, err := reportDigest(repoDir, id)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	name := "bug-check-" + now.Format("20060102T150405.000Z") + ".md"
	source := strings.Join(strings.Fields(c.Source), " ")
	body := fmt.Sprintf("---\nchecked_at: %s\nverdict: %s\nsource: %s\ndigest: %s\n---\n\n%s\n",
		now.Format(time.RFC3339), c.Verdict, source, digest, strings.TrimSpace(c.Report))
	dir := filepath.Join(repoDir, "content", "artifacts", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		return "", err
	}
	payload := map[string]string{"verdict": c.Verdict, "source": source, "digest": digest, "file": name}
	return name, store.AppendEvent(repoDir, domain.NewEvent(id, eventBugChecked, payload, EventActor()))
}

// checkGuide is the text a checking agent is pointed to.
const checkGuide = `cerne guide "check a bug an agent found"`

// bugStep is the next step of an approvable candidate (F-0789): the check's for
// a bug it decides, otherwise approve, the step every other card takes.
func bugStep(repoDir, projDir string, f store.Feature, why string, open bool, approve func() (Step, error)) (Step, error) {
	route, reason, err := RouteBug(repoDir, projDir, f)
	if err != nil {
		return Step{}, err
	}
	if route == BugRouteNone {
		s, err := approve()
		s.BugApproval = domain.IsBugID(f.ID)
		return s, err
	}
	s := Step{State: string(f.State), Actor: ActorHuman, BugApproval: true}
	human := "'cerne feature approve " + f.ID + "'"
	switch {
	case route == BugRoutePerson:
		s.Step = why + "; " + reason + ": a human runs " + human
	case route == BugRouteTracker:
		s.Step = why + "; " + reason + ": a human moves it, then 'cerne mirror sync' records it"
	case open:
		s.Step = why + ": a human answers them, then an independent check decides it"
	case route == BugRouteComplete:
		s.CheckReason = reason
		s.Actor, s.Step = ActorAgent, reason+": complete it (cerne pull, edit its spec.md, cerne push), then check it again ("+checkGuide+")"
	default:
		s.Actor, s.CheckReason = ActorAgent, why
		s.Step = why + " and an independent check decides it: start an agent with a fresh context that did not find the bug (" + checkGuide + "); if you cannot start one, ask a person to run " + human
		s.Command = "cerne bug verify " + f.ID + ` --verdict <confirmed|not-a-bug|unsure> --source "<where the expected behavior is written>" --file <report.md>`
	}
	return s, nil
}

// CheckApproveGate is the human gate of a typed approve. A candidate bug the
// check decides is not an agent's to approve, whatever gates.approve says.
func CheckApproveGate(repoDir, projDir, id string) error {
	gate := projectGates(projDir).ApproveGate()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil || !AgentEnv() {
		return CheckHumanGate(gate) // the transition names a missing card
	}
	route, why, err := RouteBug(repoDir, projDir, f)
	switch {
	case err != nil:
		return err
	case route == BugRouteNone:
		return CheckHumanGate(gate)
	case route == BugRoutePerson || route == BugRouteTracker:
		return fmt.Errorf("%w: %s — a person approves %s, not an agent%s", ErrHumanGate, why, f.ID, humanEscape)
	}
	return fmt.Errorf("%w: an agent does not approve a bug it found: an independent agent checks it and cerne bug verify %s records the answer — read '%s'%s", ErrHumanGate, f.ID, checkGuide, humanEscape)
}

// holdForCheck keeps out of an agent's approval of an epic the candidate bugs
// that are not its to approve, with a line for each (F-0789). A person takes
// them all, and that approval clears the undone mark.
func holdForCheck(repoDir, projDir string, children []store.Feature, agentAct bool) (rest []store.Feature, lines []string, err error) {
	if !agentAct {
		for i := range children {
			children[i].ApprovalUndone = false
		}
		return children, nil, nil
	}
	for _, c := range children {
		route, why, err := RouteBug(repoDir, projDir, c)
		switch {
		case err != nil:
			return nil, nil, err
		case route == BugRouteNone:
			rest = append(rest, c)
		case route == BugRoutePerson || route == BugRouteTracker:
			lines = append(lines, fmt.Sprintf("%s stays in candidate: %s", c.ID, why))
		default:
			lines = append(lines, fmt.Sprintf("%s stays in candidate: it needs the independent check — cerne bug verify %s records it", c.ID, c.ID))
		}
	}
	return rest, lines, nil
}
