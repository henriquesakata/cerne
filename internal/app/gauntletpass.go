package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/store"
)

// domain.EventCriticPass records one pass of the critic over a feature
// (F-0593) in the backend's event log. It is the one definition of the record; the
// Gauntlet readers that come after it read gauntlet.* events by entity id:
//
//	type       "gauntlet.critic_pass"
//	entity_id  the feature id
//	payload    pass     the pass number, in decimal ("3")
//	           majors   the majors the critic found, in decimal ("2")
//	           fixed    JSON array of strings, one per major with that
//	           refuted  disposition ("[]" when none); their lengths add
//	           limits   up to majors
//	           minors   the minors the critic found, in decimal ("3")
//	           minor_fixed, minor_refuted, minor_limits
//	                    the same three lists for the minors
//
// The four minor keys come together; a pass with none of them was recorded
// before F-0788 and has no record of minors, never zero.
//
// A later event with the same pass replaces the earlier one: the latest of
// each number counts. domain.ParseCriticPass reads the payload.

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
		passes, err := CriticPasses(repoDir, id)
		if err != nil {
			return "", err
		}
		replaced = slices.ContainsFunc(passes, func(q gauntlet.CriticPass) bool { return q.N == p.N })
		if err := AppendCriticPass(repoDir, id, p); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: critic pass %d of %s", p.N, id), nil
	})
	return replaced, err
}

// AppendCriticPass writes pass p of feature id on the event log of the clone,
// with no commit of its own: the write that calls it carries it (F-0805).
func AppendCriticPass(repoDir, id string, p gauntlet.CriticPass) error {
	if _, err := store.LoadFeature(repoDir, id); err != nil {
		return fmt.Errorf("feature %s: %w", id, err)
	}
	return store.AppendEvent(repoDir, domain.NewEvent(id, domain.EventCriticPass, criticPayload(p), EventActor()))
}

// CriticPassRecords counts the events of feature id that record exactly p: a
// command compares it before and after a send to know what the send wrote.
func CriticPassRecords(repoDir, id string, p gauntlet.CriticPass) (n int, err error) {
	evs, err := store.ReadEvents(repoDir)
	want := criticPayload(p)
	for _, ev := range evs {
		if ev.Type == domain.EventCriticPass && ev.EntityID == id && maps.Equal(ev.Payload, want) {
			n++
		}
	}
	return n, err
}

func criticPayload(p gauntlet.CriticPass) map[string]string {
	payload := map[string]string{
		"pass":    strconv.Itoa(p.N),
		"majors":  strconv.Itoa(p.Majors),
		"fixed":   jsonList(p.Fixed),
		"refuted": jsonList(p.Refuted),
		"limits":  jsonList(p.Limits),
	}
	if p.Minors != nil {
		payload["minors"] = strconv.Itoa(*p.Minors)
		payload["minor_fixed"] = jsonList(p.MinorFixed)
		payload["minor_refuted"] = jsonList(p.MinorRefuted)
		payload["minor_limits"] = jsonList(p.MinorLimits)
	}
	return payload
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
		if ev.Type != domain.EventCriticPass {
			continue
		}
		rec, err := domain.ParseCriticPass(ev.Payload)
		if err != nil {
			if bad[ev.EntityID] == nil {
				bad[ev.EntityID] = fmt.Errorf("%s event %s of %s: %w", domain.EventCriticPass, ev.ID, ev.EntityID, err)
			}
			continue
		}
		p := gauntlet.CriticPass(rec)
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
