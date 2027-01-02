package app

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// LinkResult is what LinkWorkRefs changed: Handoff is the pending HO- changed
// with the work ("" when it has none); Added and Removed are the ids that
// actually moved (both empty: nothing was written).
type LinkResult struct {
	Work, Handoff  string
	Added, Removed []string
	GoalChanged    bool // the goal was set, replaced or cleared (F-0835)
}

// LinkWorkRefs adds and removes refs of an active work and of its pending
// handoff in one commit (F-0678), so a new `work handoff` does not undo the
// correction and the board marks the right cards. expectHO ("" from `work
// link`) is the handoff the caller meant: it must still be pending inside the
// commit, else ErrHandoffNotPending and nothing is written. add is validated like
// `work start --ref`; an id in both lists is refused; a no-op writes nothing.
// goal, when given, becomes the work's goal in the same commit, "" clearing it
// (F-0835).
func LinkWorkRefs(repoDir, projDir, workID, expectHO string, add, remove []string, goal ...string) (LinkResult, error) {
	var res LinkResult
	wanted, err := cleanGoal(strings.Join(goal, ""))
	if err != nil {
		return res, err
	}
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		res = LinkResult{}
		w, err := store.LoadWork(repoDir, domain.CanonicalID(strings.TrimSpace(workID)))
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("activity %s not found in the backend", workID)
		}
		if err != nil {
			return "", err
		}
		if expectHO != "" { // the caller named a handoff: it must still be the pending one, checked under the lock
			if h, err := loadPendingHandoff(repoDir, expectHO); err != nil {
				return "", err
			} else if h.FromWork != w.ID {
				return "", fmt.Errorf("%w: %s no longer belongs to %s", ErrHandoffNotPending, expectHO, w.ID)
			}
		}
		if w.State != domain.WorkActive {
			return "", fmt.Errorf("activity %s is %s, not active: link applies to an active work", w.ID, w.State)
		}
		canonAdd := make([]string, len(add))
		for i, r := range add {
			canonAdd[i] = domain.CanonicalID(r)
		}
		cleaned, err := validateWorkRefs(repoDir, canonAdd)
		if err != nil {
			return "", err
		}
		var canon []string
		for _, r := range remove {
			if r = domain.CanonicalID(strings.TrimSpace(r)); r != "" {
				canon = append(canon, r)
			}
		}
		for _, r := range cleaned {
			if slices.Contains(canon, r) {
				return "", fmt.Errorf("--ref and --unlink both name %s", r)
			}
		}
		refs, added, removed, _, err := relink(w.Refs, cleaned, canon)
		if err != nil {
			return "", err
		}
		res = LinkResult{Work: w.ID, Added: added, Removed: removed, GoalChanged: len(goal) > 0 && wanted != w.Goal}
		if res.GoalChanged {
			w.Goal = wanted
		}
		w.Refs = refs
		return saveLink(repoDir, w, &res)
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		err = nil
	}
	return res, err
}

// saveLink writes the changes res names on w and, for the refs, on its pending
// handoff, inside a mutation: it returns the commit message, "" with no change.
func saveLink(repoDir string, w store.Work, res *LinkResult) (string, error) {
	moved := len(res.Added)+len(res.Removed) > 0
	if !moved && !res.GoalChanged {
		return "", nil
	}
	w.UpdatedAt = time.Now().UTC()
	if err := store.SaveWork(repoDir, w); err != nil {
		return "", err
	}
	if res.GoalChanged {
		if err := store.AppendEvent(repoDir, domain.NewEvent(w.ID, "work.goal", map[string]string{"goal": w.Goal}, EventActor())); err != nil {
			return "", err
		}
	}
	if !moved {
		return "cerne: goal of " + w.ID, nil
	}
	if err := appendRefEvents(repoDir, "work", w.ID, res.Added, res.Removed); err != nil {
		return "", err
	}
	h, ok, err := pendingHandoffOf(repoDir, w.ID)
	if err != nil || !ok {
		return "cerne: link " + w.ID, err
	}
	h.Refs, h.UpdatedAt = w.Refs, w.UpdatedAt
	if err := store.SaveHandoff(repoDir, h); err != nil {
		return "", err
	}
	res.Handoff = h.ID
	return "cerne: link " + w.ID, appendRefEvents(repoDir, "handoff", h.ID, res.Added, res.Removed)
}

// LinkHandoff is LinkWorkRefs reached from a pending handoff: it refuses a
// handoff that is not pending (ErrHandoffNotPending) and changes the origin
// work with it.
func LinkHandoff(repoDir, projDir, id string, add, remove []string) (LinkResult, error) {
	id, err := canonicalHandoffID(id)
	if err != nil {
		return LinkResult{}, err
	}
	h, err := store.LoadHandoff(repoDir, id) // any state: the pending check is LinkWorkRefs's, under the lock
	if errors.Is(err, store.ErrNotFound) {
		return LinkResult{}, fmt.Errorf("handoff %s not found in the backend: %w", id, err)
	}
	if err != nil {
		return LinkResult{}, err
	}
	return LinkWorkRefs(repoDir, projDir, h.FromWork, id, add, remove)
}

// appendRefEvents records <kind>.linked / <kind>.unlinked with the ids moved.
func appendRefEvents(repoDir, kind, id string, added, removed []string) error {
	for _, e := range []struct {
		typ string
		ids []string
	}{{kind + ".linked", added}, {kind + ".unlinked", removed}} {
		if len(e.ids) == 0 {
			continue
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, e.typ, map[string]string{"refs": strings.Join(e.ids, ",")}, EventActor())); err != nil {
			return err
		}
	}
	return nil
}

var cardIDRe = regexp.MustCompile(`\b` + domain.FeatureIDPrefix() + `-\d{4,}\b`)

// UncoveredCards lists the live cards (candidate, approved, in development)
// that handoff hoID names in its brief or next step but not in its refs, in
// the order they appear (F-0678): a card cited only as context in the work log
// is not counted. An id that does not resolve is skipped.
func UncoveredCards(repoDir, hoID string) ([]string, error) {
	h, err := store.LoadHandoff(repoDir, hoID)
	if err != nil {
		return nil, err
	}
	text, err := store.LoadHandoffContent(repoDir, hoID)
	if err != nil {
		return nil, err
	}
	if i := strings.Index(text, "\n\n"+doclang.Display(doclang.LogLabel, store.DocsLanguage(repoDir))+":\n"); i >= 0 {
		text = text[:i]
	}
	var out []string
	for _, id := range cardIDRe.FindAllString(domain.WithoutBaseIDs(text+"\n"+h.Next), -1) {
		if slices.Contains(h.Refs, id) || slices.Contains(out, id) {
			continue
		}
		f, err := store.LoadFeature(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		switch f.State {
		case domain.StateCandidate, domain.StateApproved, domain.StateInDevelopment:
			out = append(out, id)
		}
	}
	return out, nil
}
