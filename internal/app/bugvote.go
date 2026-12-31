package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The second vote of the independent check (F-0802).

// bugSituation is where the recorded checks of a candidate bug leave it.
type bugSituation int

const (
	bugToCheck bugSituation = iota
	bugToComplete
	bugSecondVote
	bugToReject
	bugDisputed
)

// bugFold is the situation and what its step names.
type bugFold struct {
	at     bugSituation
	digest string // report the unsure of bugToComplete was about
	card   string // a cited card that still handles the defect
	twice  bool   // two unsure, rather than verdicts that disagree
}

// foldChecks reads the checks of a card in recorded order. handles says whether
// a card cited with --handled-by still handles the defect.
func foldChecks(checks []map[string]string, handles func(string) bool) bugFold {
	var b bugFold
	for _, c := range checks {
		cited := c["handled_by"]
		handled := c["verdict"] == verdictNotABug && cited != "" && handles(cited)
		if handled {
			b.card = cited
		}
		if b.at == bugDisputed {
			continue
		}
		voted := b.at == bugSecondVote || b.at == bugToReject
		switch c["verdict"] {
		case VerdictConfirmed:
			if voted {
				b.at = bugDisputed
			}
		case verdictNotABug:
			if handled || voted {
				b.at = bugToReject
			} else {
				b.at = bugSecondVote
			}
		case VerdictUnsure:
			if b.at == bugToCheck {
				b.at, b.digest = bugToComplete, c["digest"]
			} else {
				b.at, b.twice = bugDisputed, b.at == bugToComplete
			}
		}
	}
	return b
}

// handlesDefect says whether a card cited with --handled-by still handles the
// defect: it exists and nobody dropped or replaced it.
func handlesDefect(repoDir string) func(string) bool {
	return func(id string) bool {
		f, err := store.LoadFeature(repoDir, id)
		return err == nil && f.State != domain.StateRejected && f.State != domain.StateSuperseded
	}
}

// routeByChecks is the route the recorded checks of bug id leave it on, and why.
func routeByChecks(repoDir, id string) (BugRoute, string, error) {
	checks, err := bugChecks(repoDir, id)
	if err != nil {
		return BugRouteNone, "", err
	}
	fold := foldChecks(checks, handlesDefect(repoDir))
	var files []string
	for _, c := range checks {
		files = append(files, c["file"])
	}
	reports := " (reports: " + strings.Join(files, ", ") + ")"
	switch {
	case fold.at == bugSecondVote:
		return BugRouteSecondVote, "one independent check answered not-a-bug, so it takes a second vote", nil
	case fold.at == bugToReject && fold.card != "":
		return BugRouteReject, "an independent check answered not-a-bug and " + fold.card + " handles the defect — name that card in the reason", nil
	case fold.at == bugToReject:
		return BugRouteReject, "two independent checks answered not-a-bug — name their reports in the reason" + reports, nil
	case fold.at == bugDisputed && fold.twice:
		return BugRouteDisputed, "two independent checks were not sure" + reports, nil
	case fold.at == bugDisputed:
		return BugRouteDisputed, "the independent checks disagreed" + reports, nil
	case fold.at == bugToComplete:
		digest, err := reportDigest(repoDir, id)
		if err != nil {
			return BugRouteNone, "", err
		}
		if digest == fold.digest {
			return BugRouteComplete, "a check was unsure and the report has not changed since", nil
		}
	}
	return BugRouteCheck, "", nil
}

// voteStep is the step of the three situations the second vote opens; ok is
// false on any other route. They come before the spec impediments: a report
// about to be rejected needs no completing.
func voteStep(id string, route BugRoute, why string) (Step, bool) {
	s := Step{State: string(domain.StateCandidate), Actor: ActorAgent, BugApproval: true, CheckReason: why}
	approve := "'cerne feature approve " + id + "'"
	reject := "cerne feature reject " + id + ` --reason "…"`
	s.VoteRun = approve + " or '" + reject + "'"
	switch route {
	case BugRouteSecondVote:
		s.opens = KindBugCheck
		s.Step = why + ": " + AnnounceAsk(KindBugCheck, id) + ", then start another agent with a fresh context that did not find the bug and did not make the first check, " +
			"do not tell it there was one (" + checkGuide + "), and record its answer with cerne bug verify; if you cannot start one, ask a person"
		s.Command = verifyTemplate(id)
	case BugRouteReject:
		s.Step = why + ": reject it; if a report says it is a new wish, register the idea first with cerne idea new"
		s.Command, s.VoteRun = reject, "'"+reject+"'"
	case BugRouteDisputed:
		s.Actor, s.CheckReason = ActorHuman, ""
		s.Step = why + ": a human decides and runs " + s.VoteRun
	default:
		return Step{}, false
	}
	return s, true
}

func verifyTemplate(id string) string {
	return "cerne bug verify " + id + ` --verdict <confirmed|not-a-bug|unsure> --source "<where the expected behavior is written>" --file <report.md>`
}

// BugVote is the situation the card page shows a line for: second_vote, reject
// or person, by the checks; empty otherwise, also when it cannot be read.
func BugVote(repoDir, projDir string, f store.Feature) string {
	route, _, err := RouteBug(repoDir, projDir, f)
	if err != nil {
		return ""
	}
	return map[BugRoute]string{BugRouteSecondVote: "second_vote", BugRouteReject: "reject", BugRouteDisputed: "person"}[route]
}

// checkNotRecorded refuses a report a check of the card already gave: the same
// report does not vote twice, whatever the verdict.
func checkNotRecorded(repoDir, id, report string) error {
	checks, err := bugChecks(repoDir, id)
	if err != nil {
		return err
	}
	for _, c := range checks {
		stored, err := os.ReadFile(filepath.Join(repoDir, "content", "artifacts", id, filepath.Base(c["file"])))
		if err != nil {
			continue // a report that is gone cannot be compared
		}
		if _, body, ok := strings.Cut(string(stored), "\n---\n"); ok && strings.TrimSpace(body) == strings.TrimSpace(report) {
			return fmt.Errorf("%w: this report is already recorded on %s as %s (%s) — the same check does not count twice", ErrBugCheck, id, c["verdict"], c["file"])
		}
	}
	return nil
}

// checkHandledBy refuses a --handled-by that names no card able to handle id.
func checkHandledBy(repoDir, id, card string) error {
	if card == "" {
		return nil
	}
	if card == id {
		return fmt.Errorf("%w: --handled-by %s is the bug itself", ErrBugCheck, card)
	}
	f, err := store.LoadFeature(repoDir, card)
	switch {
	case !domain.IsFeatureID(card) || errors.Is(err, store.ErrNotFound):
		return fmt.Errorf("%w: --handled-by %s not found in backend", ErrBugCheck, card)
	case err != nil:
		return err
	case f.State == domain.StateRejected || f.State == domain.StateSuperseded:
		return fmt.Errorf("%w: %s is %s, so nobody handles the defect there — record not-a-bug without --handled-by, for the second vote", ErrBugCheck, card, f.State)
	}
	return nil
}

// checkAgentEndsBug refuses an agent that would end a candidate bug the checks
// still owe a vote or a person's word. A person ends it in any situation.
func checkAgentEndsBug(repoDir, projDir string, f store.Feature) error {
	if !domain.IsBugID(f.ID) || f.State != domain.StateCandidate || !BugCheckOn(projDir) {
		return nil
	}
	checks, err := bugChecks(repoDir, f.ID)
	if err != nil {
		return err
	}
	at := foldChecks(checks, handlesDefect(repoDir)).at
	switch {
	case at != bugSecondVote && at != bugDisputed:
		return nil
	case trackerOwns(projDir, f) || f.ApprovalUndone:
		return fmt.Errorf("%w: the checks of %s do not let an agent end it — only a person ends it, and a person may decide in any situation%s", ErrHumanGate, f.ID, humanEscape)
	case at == bugSecondVote:
		return fmt.Errorf("%w: %s has one independent not-a-bug, and an agent ends it only after a second one, or one naming the card that handles the defect — 'cerne next %s' gives the step; a person may decide now%s", ErrHumanGate, f.ID, f.ID, humanEscape)
	}
	return fmt.Errorf("%w: the independent checks of %s disagreed or were twice unsure, so it is a person's to end — a person may decide%s", ErrHumanGate, f.ID, humanEscape)
}
