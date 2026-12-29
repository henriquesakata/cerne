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

func isBug(id string) bool { return strings.HasPrefix(id, "B-") }

// trackerOwns reports that the approval of f is the move of its issue.
func trackerOwns(projDir string, f store.Feature) bool {
	return f.Mirror != nil && projectGates(projDir).ApproveGate() == project.GateTracker
}

// RouteBug says who decides candidate bug f and, past the plain check, why.
func RouteBug(repoDir, projDir string, f store.Feature) (BugRoute, string, error) {
	if !isBug(f.ID) || f.State != domain.StateCandidate || !BugCheckOn(projDir) {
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
	if n := len(checks); n > 0 && checks[n-1]["verdict"] == VerdictUnsure {
		digest, err := reportDigest(repoDir, f.ID)
		if err != nil {
			return BugRouteNone, "", err
		}
		if checks[n-1]["digest"] == digest {
			return BugRouteComplete, "the last check was unsure and the report has not changed since", nil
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

// recordCheck writes a check that approves nothing.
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
		res.File, err = writeBugCheck(repoDir, id, c)
		return fmt.Sprintf("cerne: bug check %s: %s", id, c.Verdict), err
	})
	return res, err
}

// gateBugCheck refuses a check of f that must write nothing and, for a
// confirmed, says why it is only recorded.
func gateBugCheck(repoDir, projDir string, f store.Feature, c BugCheck) (held string, err error) {
	switch {
	case !isBug(f.ID):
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
