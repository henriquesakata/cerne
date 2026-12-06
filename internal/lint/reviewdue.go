package lint

import (
	"fmt"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleReviewDue flags knowledge nobody has reviewed lately (F-0578): an active
// note or runbook past the review window, and an active note, runbook or
// decision whose content changed after its last review. Advisory: it never
// fails the lint and never moves a state — the curator answers with keep.
const RuleReviewDue = "review-due"

// reviewDueSince is the day the rule entered (F-0578 criterion 6): an entity
// never reviewed counts its window from the later of its creation and this
// day, so the notes and runbooks that already existed are not all flagged at
// once.
var reviewDueSince = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

// reviewDueFindings returns the review-due findings. windowDays<=0 is the
// 180-day default of stale-decision; now is injected so the rule is
// deterministic under test. A decision is never charged for age (F-0385) and a
// durable note is out of every age warning; the content check covers all.
func reviewDueFindings(repoDir string, decisions []store.Decision, notes []store.Note, runbooks []store.Runbook, windowDays int, now time.Time) ([]Finding, error) {
	if windowDays <= 0 {
		windowDays = defaultStaleDecisionDays
	}
	window := time.Duration(windowDays) * 24 * time.Hour
	var findings []Finding
	check := func(kind, id, keep string, rv *store.Review, created time.Time, ageApplies bool) error {
		if ageApplies {
			base, last := created, "never reviewed"
			if rv != nil {
				base, last = rv.At, "last reviewed "+rv.At.Format(time.DateOnly)
			} else if reviewDueSince.After(base) {
				base = reviewDueSince
			}
			if age := now.Sub(base); age > window {
				findings = append(findings, Finding{Rule: RuleReviewDue, Entity: id, Fix: keep, Detail: fmt.Sprintf(
					"%s %s: %s, %d days past the %d-day review window — confirm it still holds with '%s'", kind, id, last, int(age.Hours()/24)-windowDays, windowDays, keep)})
			}
		}
		if rv == nil {
			return nil
		}
		hash, err := store.ReviewContentHash(repoDir, kind, id)
		if err != nil {
			return err
		}
		if hash != rv.ContentHash {
			findings = append(findings, Finding{Rule: RuleReviewDue, Entity: id, Fix: keep, Detail: fmt.Sprintf(
				"%s %s: the content changed after its last review (%s) — read it again and confirm with '%s'", kind, id, rv.At.Format(time.DateOnly), keep)})
		}
		return nil
	}
	for _, n := range notes {
		if n.State == domain.NoteActive {
			if err := check("note", n.ID, "cerne note keep "+n.ID, n.Review, n.CreatedAt, !n.Durable); err != nil {
				return nil, err
			}
		}
	}
	for _, rb := range runbooks {
		if rb.State == domain.RunbookActive {
			if err := check("runbook", rb.ID, "cerne runbook keep "+rb.ID, rb.Review, rb.CreatedAt, true); err != nil {
				return nil, err
			}
		}
	}
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			if err := check("decision", d.ID, "cerne decision keep "+d.ID, d.Review, d.CreatedAt, false); err != nil {
				return nil, err
			}
		}
	}
	return findings, nil
}
