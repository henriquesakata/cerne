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

// reviewTarget is one active entity review-due watches. A decision is never charged
// for age (F-0385) and a durable note is out of every age warning; the content
// check covers all.
type reviewTarget struct {
	kind, id   string
	rv         *store.Review
	created    time.Time
	ageApplies bool
}

func (r reviewTarget) keep() string { return "cerne " + r.kind + " keep " + r.id }

func reviewedEntities(decisions []store.Decision, notes []store.Note, runbooks []store.Runbook) []reviewTarget {
	var out []reviewTarget
	for _, n := range notes {
		if n.State == domain.NoteActive {
			out = append(out, reviewTarget{"note", n.ID, n.Review, n.CreatedAt, !n.Durable})
		}
	}
	for _, rb := range runbooks {
		if rb.State == domain.RunbookActive {
			out = append(out, reviewTarget{"runbook", rb.ID, rb.Review, rb.CreatedAt, true})
		}
	}
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			out = append(out, reviewTarget{"decision", d.ID, d.Review, d.CreatedAt, false})
		}
	}
	return out
}

// reviewDueFindings is review-due, entity by entity: the age, which the day
// decides, then the content finding of changed (reviewChangedFindings).
// windowDays<=0 is the 180-day default of stale-decision; now is injected so the
// rule is deterministic under test.
func reviewDueFindings(decisions []store.Decision, notes []store.Note, runbooks []store.Runbook, changed []Finding, windowDays int, now time.Time) []Finding {
	if windowDays <= 0 {
		windowDays = defaultStaleDecisionDays
	}
	window := time.Duration(windowDays) * 24 * time.Hour
	edited := map[string]Finding{}
	for _, f := range changed {
		edited[f.Entity] = f
	}
	var findings []Finding
	for _, r := range reviewedEntities(decisions, notes, runbooks) {
		base, last := r.created, "never reviewed"
		if r.rv != nil {
			base, last = r.rv.At, "last reviewed "+r.rv.At.Format(time.DateOnly)
		} else if reviewDueSince.After(base) {
			base = reviewDueSince
		}
		if age := now.Sub(base); r.ageApplies && age > window {
			findings = append(findings, Finding{Rule: RuleReviewDue, Entity: r.id, Fix: r.keep(), Detail: fmt.Sprintf(
				"%s %s: %s, %d days past the %d-day review window — confirm it still holds with '%s'", r.kind, r.id, last, int(age.Hours()/24)-windowDays, windowDays, r.keep())})
		}
		if f, ok := edited[r.id]; ok {
			findings = append(findings, f)
		}
	}
	return findings
}

// reviewChangedFindings is the review-due findings the content decides.
func reviewChangedFindings(pass *Pass, repoDir string, decisions []store.Decision, notes []store.Note, runbooks []store.Runbook) ([]Finding, error) {
	var findings []Finding
	for _, r := range reviewedEntities(decisions, notes, runbooks) {
		if r.rv == nil {
			continue
		}
		hash, err := contentHash(pass, repoDir, r.kind, r.id)
		if err != nil {
			return nil, err
		}
		if hash != r.rv.ContentHash {
			findings = append(findings, Finding{Rule: RuleReviewDue, Entity: r.id, Fix: r.keep(), Detail: fmt.Sprintf(
				"%s %s: the content changed after its last review (%s) — read it again and confirm with '%s'", r.kind, r.id, r.rv.At.Format(time.DateOnly), r.keep())})
		}
	}
	return findings, nil
}
