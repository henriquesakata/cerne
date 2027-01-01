package lint

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleStaleDecision flags an active decision that shows a sign of abandonment
// (F-0385). Advisory: it never fails the lint and never moves a state — the
// human answers with keep, retire or supersede.
const RuleStaleDecision = "stale-decision"

// defaultStaleDecisionDays is N, the review window of signal 1, when the
// caller passes none.
const defaultStaleDecisionDays = 180

// decisionMentionRx finds decision ids in a doc: the same whole-word id match
// ref-to-superseded uses (wordMatcher, B-0101), for every decision in one pass.
var decisionMentionRx = &wordMatcher{rx: regexp.MustCompile(`(?i)D-\d+`), needStart: true, needEnd: true}

// decisionIDs is the decision ids a document mentions, in order of first mention.
func decisionIDs(doc []byte) (ids []string) {
	text := domain.WithoutBaseIDs(string(doc))
	for _, loc := range decisionMentionRx.FindAllStringIndex(text, -1) {
		if id := strings.ToUpper(text[loc[0]:loc[1]]); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// decisionCitations is what stale-decision reads from documents: the active
// decisions a live or delivered entity cites, and the abandoned features that
// cite each one.
func decisionCitations(pass *Pass, repoDir string, features []store.Feature, decisions []store.Decision, notes []store.Note, runbooks []store.Runbook) (inForce map[string]bool, abandonedBy map[string][]string, err error) {
	active := map[string]bool{}
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			active[d.ID] = true
		}
	}
	if len(active) == 0 {
		return nil, nil, nil
	}

	inForce = map[string]bool{}         // cited by a live or delivered entity
	abandonedBy = map[string][]string{} // decision → "F-0001 rejected", in feature order
	// mentions returns the active decisions the docs at rels cite, minus self.
	mentions := func(self string, rels ...string) ([]string, error) {
		var ids []string
		for _, rel := range rels {
			cites, err := fact(pass, repoDir, "decisions", rel, decisionIDs)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, id := range cites {
				if active[id] && id != self && !slices.Contains(ids, id) {
					ids = append(ids, id)
				}
			}
		}
		return ids, nil
	}
	if err := citedByCards(repoDir, features, mentions, inForce, abandonedBy); err != nil {
		return nil, nil, err
	}
	err = citedByKnowledge(decisions, notes, runbooks, mentions, inForce)
	return inForce, abandonedBy, err
}

// citedByCards marks what each feature's documents cite, by the feature's state.
func citedByCards(repoDir string, features []store.Feature, mentions func(self string, rels ...string) ([]string, error), inForce map[string]bool, abandonedBy map[string][]string) error {
	for _, f := range features {
		entries, err := os.ReadDir(filepath.Join(repoDir, "content", "features", f.ID))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var rels []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				rels = append(rels, "content/features/"+f.ID+"/"+e.Name())
			}
		}
		ids, err := mentions("", rels...)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if f.State == domain.StateRejected || f.State == domain.StateSuperseded {
				abandonedBy[id] = append(abandonedBy[id], f.ID+" "+string(f.State))
			} else {
				inForce[id] = true
			}
		}
	}
	return nil
}

// citedByKnowledge marks what active notes, runbooks and decisions cite.
func citedByKnowledge(decisions []store.Decision, notes []store.Note, runbooks []store.Runbook, mentions func(self string, rels ...string) ([]string, error), inForce map[string]bool) error {
	markLive := func(self, rel string) error {
		ids, err := mentions(self, rel)
		for _, id := range ids {
			inForce[id] = true
		}
		return err
	}
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		for _, id := range n.Informs {
			inForce[id] = true
		}
		if err := markLive("", "content/notes/"+n.ID+".md"); err != nil {
			return err
		}
	}
	for _, rb := range runbooks {
		if rb.State == domain.RunbookActive {
			if err := markLive("", "content/runbooks/"+rb.ID+".md"); err != nil {
				return err
			}
		}
	}
	for _, d := range decisions {
		if d.State == domain.DecisionActive {
			if err := markLive(d.ID, "content/decisions/"+d.ID+".md"); err != nil {
				return err
			}
		}
	}
	return nil
}

// staleDecisionFindings flags an active decision on one of two signals of the
// entity graph, never on age alone (a founding decision is the most durable):
//
//  1. it is cited only by abandoned features (rejected/superseded) — at
//     least one — and by no live feature, delivered feature
//     (implemented/done: the decision is in force in what shipped), active
//     note (body or --informs), active runbook or other active decision, and
//     has not been reviewed for more than windowDays. A reference's
//     --informs is the source that motivated it, no proof of use: it never
//     counts;
//  2. every one of its components is on a newer active decision created
//     after its last review (D-0002 axis) — a possible successor.
//
// The review is ReviewedAt ('cerne decision keep') or, unreviewed, CreatedAt:
// a keep holds until a new signal — windowDays more without a live citation,
// or an overlapping decision created after it. windowDays<=0 is the 180-day
// default; now is injected so the rule is deterministic under test.
func staleDecisionFindings(decisions []store.Decision, inForce map[string]bool, abandonedBy map[string][]string, windowDays int, now time.Time) []Finding {
	if windowDays <= 0 {
		windowDays = defaultStaleDecisionDays
	}
	window := time.Duration(windowDays) * 24 * time.Hour
	var findings []Finding
	for _, d := range decisions {
		if d.State != domain.DecisionActive {
			continue
		}
		base := d.CreatedAt
		if d.ReviewedAt != nil && d.ReviewedAt.After(base) {
			base = *d.ReviewedAt
		}
		var reasons []string
		if age := now.Sub(base); !inForce[d.ID] && len(abandonedBy[d.ID]) > 0 && age > window {
			reasons = append(reasons, fmt.Sprintf("cited only by abandoned features (%s) and by no live or delivered entity, unreviewed for %d days", strings.Join(abandonedBy[d.ID], ", "), int(age.Hours()/24)))
		}
		var newer []string
		if len(d.Components) > 0 {
			for _, e := range decisions {
				if e.State == domain.DecisionActive && e.ID != d.ID && e.CreatedAt.After(base) && containsAll(e.Components, d.Components) {
					newer = append(newer, e.ID)
				}
			}
		}
		by := "D-…"
		if len(newer) > 0 {
			by = newer[0]
			reasons = append(reasons, fmt.Sprintf("every component (%s) is also on the newer active %s, a possible successor", strings.Join(d.Components, ", "), strings.Join(newer, ", ")))
		}
		if len(reasons) == 0 {
			continue
		}
		findings = append(findings, Finding{
			Rule:   RuleStaleDecision,
			Entity: d.ID,
			Detail: fmt.Sprintf("%s — confirm it with 'cerne decision keep %[2]s', retire it with 'cerne decision retire %[2]s --reason \"…\"' or supersede it with 'cerne decision supersede %[2]s --by %[3]s --reason \"…\"'", strings.Join(reasons, "; "), d.ID, by),
		})
	}
	return findings
}

// containsAll reports whether every element of sub is in set.
func containsAll(set, sub []string) bool {
	for _, s := range sub {
		if !slices.Contains(set, s) {
			return false
		}
	}
	return true
}
