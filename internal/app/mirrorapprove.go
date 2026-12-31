package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
	"github.com/henriquesakata/cerne/internal/tracker"
)

// approveFromTracker approves, under [gates] approve = "tracker", each
// candidate linked to an issue the sync just listed in one of its tracker's
// approved_statuses (F-0567); status is each listed issue's status, by URL.
// The checks are the approve's own: a card one of them stops stays a
// candidate, with one note naming the issue and the impediments, and the
// next sync tries again. A card whose approval a person reverted is held
// until the sync sees its issue outside the approval statuses.
func approveFromTracker(repoDir, projDir string, cfg project.MirrorConfig, status map[string]string, rep *MirrorSyncReport) error {
	if projectGates(projDir).ApproveGate() != project.GateTracker {
		return nil
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return err
	}
	for _, f := range features {
		if f.State != domain.StateCandidate || f.Mirror == nil {
			continue
		}
		st, listed := status[f.Mirror.URL]
		switch {
		case !listed:
			continue
		case !approvalStatus(cfg, f.Mirror.Tracker, st):
			if f.ApprovalHeld {
				if err := releaseApprovalHold(repoDir, projDir, f.ID); err != nil {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync: %s: %v", f.ID, err))
				}
			}
			continue
		case f.ApprovalHeld:
			rep.Notes = append(rep.Notes, fmt.Sprintf("cerne: mirror sync: %s not approved from %s %s (%s): a person reverted its approval; move the issue out of the approval statuses and back to approve it again", f.ID, f.Mirror.Tracker, f.Mirror.ID, st))
			continue
		}
		if why := trackerApproveBlocked(repoDir, projDir, f.ID); why != "" {
			rep.Notes = append(rep.Notes, fmt.Sprintf("cerne: mirror sync: %s not approved from %s %s (%s): %s", f.ID, f.Mirror.Tracker, f.Mirror.ID, st, why))
			continue
		}
		op := telemetry.StartOp("backend")
		_, err := transitionFeature(op, repoDir, projDir, f.ID, domain.ActionApprove, "", "", nil, false, nil, srcCLI,
			&trackerApproval{Issue: f.Mirror.ID, Status: st, RecordedBy: EventActor()}, "", nil, nil)
		if err != nil {
			op.End("error")
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync: %s not approved from %s %s (%s): %v", f.ID, f.Mirror.Tracker, f.Mirror.ID, st, err))
			continue
		}
		op.End("ok")
		rep.Approved = append(rep.Approved, f.ID)
	}
	return nil
}

// promoteFromTracker promotes, under [gates] approve = "tracker", each active
// idea linked to an issue the sync just listed in one of its tracker's
// approved_statuses (F-0570), through the idea promote's own core; the card
// it mints carries the issue link, so approveFromTracker tries it in the same
// sync. An idea a person handed back is held until the sync sees its issue
// outside the approval statuses. A refused title is a note with the command
// that resolves it; an idea promoted meanwhile is skipped.
func promoteFromTracker(repoDir, projDir string, cfg project.MirrorConfig, status map[string]string, rep *MirrorSyncReport) error {
	if projectGates(projDir).ApproveGate() != project.GateTracker {
		return nil
	}
	ideas, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return err
	}
	for _, i := range ideas {
		if i.State != domain.IdeaActive || i.Mirror == nil {
			continue
		}
		if st, listed := status[i.Mirror.URL]; listed {
			promoteIdeaOnStatus(repoDir, projDir, cfg, i, st, rep)
		}
	}
	return nil
}

// promoteIdeaOnStatus is promoteFromTracker's step for one active idea i,
// read before the step, whose issue the sync listed in status st.
// ponytail: the hold is read from that copy, outside the promote's lock; a
// person who promotes and undoes it in between sees it promoted again. Check
// the hold inside the lock if that race ever shows up.
func promoteIdeaOnStatus(repoDir, projDir string, cfg project.MirrorConfig, i store.Idea, st string, rep *MirrorSyncReport) {
	switch {
	case !approvalStatus(cfg, i.Mirror.Tracker, st):
		if i.PromotionHeld {
			if err := releasePromotionHold(repoDir, projDir, i.ID); err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync: %s: %v", i.ID, err))
			}
		}
		return
	case i.PromotionHeld:
		rep.Notes = append(rep.Notes, fmt.Sprintf("cerne: mirror sync: %s not promoted from %s %s (%s): a person undid its promotion; move the issue out of the approval statuses and back to promote it again", i.ID, i.Mirror.Tracker, i.Mirror.ID, st))
		return
	}
	_, f, err := PromoteIdea(repoDir, projDir, i.ID, PromoteOptions{})
	switch {
	case errors.Is(err, ErrIdeaNotActive): // a person promoted it meanwhile
	case isTitleTaken(err):
		rep.Notes = append(rep.Notes, fmt.Sprintf("cerne: mirror sync: %s not promoted from %s %s (%s): its title is taken by a live card; promote it with another title: cerne idea promote %s --title \"…\"", i.ID, i.Mirror.Tracker, i.Mirror.ID, st, i.ID))
	case err != nil: // left active: the next sync tries again
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync: %s not promoted from %s %s (%s): %v", i.ID, i.Mirror.Tracker, i.Mirror.ID, st, err))
	default:
		rep.Promoted = append(rep.Promoted, f.ID)
	}
}

// isTitleTaken reports a card refused first for a title a live card has or
// nearly has (F-0775: a later problem of the list does not pick the path).
func isTitleTaken(err error) bool {
	first := Refusals(err)[0]
	return errors.Is(first, ErrSimilarExists) || errors.Is(first, ErrDuplicateTitle)
}

// releasePromotionHold clears the hold of idea id, whose issue the sync saw
// outside the approval statuses: the next move into one promotes it again.
func releasePromotionHold(repoDir, projDir, id string) error {
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		i, err := store.LoadIdea(repoDir, id)
		if err != nil || !i.PromotionHeld {
			return "", err
		}
		i.PromotionHeld = false
		return "cerne: mirror sync releases the promotion hold of " + id, store.SaveIdea(repoDir, i)
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil
	}
	return err
}

// releaseApprovalHold clears the hold of id, whose issue the sync saw outside
// the approval statuses: the next move into one approves it again.
func releaseApprovalHold(repoDir, projDir, id string) error {
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || !f.ApprovalHeld {
			return "", err
		}
		f.ApprovalHeld = false
		return "cerne: mirror sync releases the approval hold of " + id, store.SaveFeature(repoDir, f)
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil
	}
	return err
}

// approvalStatus reports whether st is one of the approved_statuses of the
// tracker named name, case ignored.
func approvalStatus(cfg project.MirrorConfig, name, st string) bool {
	i := slices.IndexFunc(cfg.Trackers, func(c tracker.Config) bool { return c.Name == name })
	return st != "" && i >= 0 && slices.ContainsFunc(cfg.Trackers[i].ApprovedStatuses, func(a string) bool { return strings.EqualFold(a, st) })
}

// trackerApproveBlocked is every impediment approve --check would list for id,
// as "code: message" joined by "; ", or "" when it is approvable.
func trackerApproveBlocked(repoDir, projDir, id string) string {
	imps, err := ApproveReadiness(repoDir, projDir, id)
	if err != nil {
		return err.Error()
	}
	var out []string
	for _, im := range imps {
		out = append(out, im.Code+": "+im.Message)
	}
	return strings.Join(out, "; ")
}

// issueOrigin opens the Problem of a card created from an issue: the key, not
// the URL, which the card's link holds (a bare URL in a spec is an
// unregistered source).
var issueOrigin = map[doclang.Lang]string{
	doclang.EN: "**Origin:** issue %s on tracker %s, in status %s",
	doclang.PT: "**Origem:** issue %s do tracker %s, no status %s",
}

// createCardFromIssue mints, for an outside issue already in one of its
// tracker's approved_statuses, a candidate linked to it (F-0567), titled by
// the issue and with its text as the spec's Problem. The URL is checked again
// inside the lock, so a racing sync never creates it twice: created false
// means the issue was linked already.
func createCardFromIssue(repoDir, projDir string, tc tracker.Config, r tracker.Remote) (store.Feature, bool, error) {
	var f store.Feature
	created := false
	err := mutateAndSnapshotLatest(repoDir, projDir, func() (string, error) {
		created = false // mutate may run again on a re-mint
		linked, err := linkedURLs(repoDir)
		if err != nil || linked[r.URL] {
			return "", err
		}
		lang := store.DocsLanguage(repoDir)
		origin, ok := issueOrigin[lang]
		if !ok {
			origin = issueOrigin[doclang.PT]
		}
		title := ideaTitle(r) // whole, up to maxIdeaTitle (B-0108)
		context := fmt.Sprintf(origin, r.ID, tc.Name, r.Status) + "\n\n" + ideaBody(r.Body)
		n := prepareFeature("F", title, "", "", nil, nil, spectmpl.StubWithContextIn(lang, title, context), false, "", "")
		n.origin, _, _ = resolveOrigin("") // a blank quote is the only error
		n.light = !projectGates(projDir).GauntletEnabled()
		if f, _, err = n.mint(repoDir); err != nil {
			return "", err
		}
		f.Mirror = &store.MirrorRef{Tracker: tc.Name, Kind: tc.Kind, ID: r.ID, URL: r.URL}
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		created = true
		return fmt.Sprintf("cerne: mirror sync creates %s from %s %s", f.ID, tc.Name, r.ID), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return f, false, nil
	}
	return f, created, err
}

// approvedStatusesOf is the approved_statuses of the tracker named name.
func approvedStatusesOf(projDir, name string) []string {
	cfg := project.MirrorSettings(projDir)
	if i := slices.IndexFunc(cfg.Trackers, func(c tracker.Config) bool { return c.Name == name }); i >= 0 {
		return cfg.Trackers[i].ApprovedStatuses
	}
	return nil
}
