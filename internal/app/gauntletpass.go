package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/store"
)

// criticPassEvent records one pass of the critic over a feature (F-0593) in
// the backend's event log. It is the one definition of the record; the
// Gauntlet readers that come after it read gauntlet.* events by entity id:
//
//	type       "gauntlet.critic_pass"
//	entity_id  the feature id
//	payload    pass     the pass number, in decimal ("3")
//	           majors   the majors the critic found, in decimal ("2")
//	           fixed    JSON array of strings, one per major with that
//	           refuted  disposition ("[]" when none); their lengths add
//	           limits   up to majors
//
// A later event with the same pass replaces the earlier one: the latest of
// each number counts.
const criticPassEvent = "gauntlet.critic_pass"

// RecordCriticPass appends pass p of feature id to the backend's event log
// and syncs it at once (the path of SetFeatureDelivery). replaced reports a
// pass with the same number recorded before. A pass whose dispositions do
// not add up to its majors, or an id the backend does not have, writes
// nothing.
func RecordCriticPass(repoDir, projDir, id string, p gauntlet.CriticPass) (replaced bool, err error) {
	if err := p.Check(); err != nil {
		return false, err
	}
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		if _, err := store.LoadFeature(repoDir, id); err != nil {
			return "", fmt.Errorf("feature %s: %w", id, err)
		}
		passes, err := CriticPasses(repoDir, id)
		if err != nil {
			return "", err
		}
		replaced = slices.ContainsFunc(passes, func(q gauntlet.CriticPass) bool { return q.N == p.N })
		payload := map[string]string{
			"pass":    strconv.Itoa(p.N),
			"majors":  strconv.Itoa(p.Majors),
			"fixed":   jsonList(p.Fixed),
			"refuted": jsonList(p.Refuted),
			"limits":  jsonList(p.Limits),
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, criticPassEvent, payload, EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: critic pass %d of %s", p.N, id), nil
	})
	return replaced, err
}

func jsonList(l []string) string {
	b, _ := json.Marshal(append([]string{}, l...)) // a []string always encodes
	return string(b)
}

// CriticPasses reads the passes recorded for feature id, the latest event of
// each number, in pass order.
func CriticPasses(repoDir, id string) ([]gauntlet.CriticPass, error) {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	byID, bad := criticPassesByID(evs)
	return byID[id], bad[id]
}

// criticPassesByID folds the critic-pass events already read into each
// feature's passes, the latest event of each number, in pass order (F-0688):
// one read of the log serves every card. A card with no event has no key. A
// malformed event spoils only its own card: that id gets an error in bad and
// no passes, and every other card is folded as usual.
func criticPassesByID(evs []domain.Event) (passes map[string][]gauntlet.CriticPass, bad map[string]error) {
	bad = map[string]error{}
	latest := map[string]map[int]gauntlet.CriticPass{}
	for _, ev := range evs {
		if ev.Type != criticPassEvent {
			continue
		}
		n, errN := strconv.Atoi(ev.Payload["pass"])
		majors, errM := strconv.Atoi(ev.Payload["majors"])
		p := gauntlet.CriticPass{N: n, Majors: majors}
		if err := errors.Join(errN, errM,
			json.Unmarshal([]byte(ev.Payload["fixed"]), &p.Fixed),
			json.Unmarshal([]byte(ev.Payload["refuted"]), &p.Refuted),
			json.Unmarshal([]byte(ev.Payload["limits"]), &p.Limits)); err != nil {
			if bad[ev.EntityID] == nil {
				bad[ev.EntityID] = fmt.Errorf("%s event %s of %s: %w", criticPassEvent, ev.ID, ev.EntityID, err)
			}
			continue
		}
		// a disposition stored as JSON null reads as none, never nil
		p.Fixed, p.Refuted, p.Limits = nonNil(p.Fixed), nonNil(p.Refuted), nonNil(p.Limits)
		if latest[ev.EntityID] == nil {
			latest[ev.EntityID] = map[int]gauntlet.CriticPass{}
		}
		latest[ev.EntityID][p.N] = p
	}
	out := make(map[string][]gauntlet.CriticPass, len(latest))
	for id, m := range latest {
		if bad[id] != nil {
			continue
		}
		out[id] = slices.SortedFunc(maps.Values(m), func(a, b gauntlet.CriticPass) int { return cmp.Compare(a.N, b.N) })
	}
	return out, bad
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
