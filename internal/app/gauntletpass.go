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
//	           minors   the minors the critic found, in decimal ("3")
//	           minor_fixed, minor_refuted, minor_limits
//	                    the same three lists for the minors
//
// The four minor keys come together; a pass with none of them was recorded
// before F-0788 and has no record of minors, never zero.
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
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, criticPassEvent, criticPayload(p), EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: critic pass %d of %s", p.N, id), nil
	})
	return replaced, err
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
		if ev.Type != criticPassEvent {
			continue
		}
		p, err := parseCriticPass(ev.Payload)
		if err != nil {
			if bad[ev.EntityID] == nil {
				bad[ev.EntityID] = fmt.Errorf("%s event %s of %s: %w", criticPassEvent, ev.ID, ev.EntityID, err)
			}
			continue
		}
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

var errCriticMinorKeys = errors.New("minors, minor_fixed, minor_refuted and minor_limits come together")

func parseCriticPass(payload map[string]string) (gauntlet.CriticPass, error) {
	n, errN := strconv.Atoi(payload["pass"])
	majors, errM := strconv.Atoi(payload["majors"])
	p := gauntlet.CriticPass{N: n, Majors: majors}
	err := errors.Join(errN, errM, parseList(payload["fixed"], &p.Fixed),
		parseList(payload["refuted"], &p.Refuted), parseList(payload["limits"], &p.Limits))
	present := 0
	for _, k := range []string{"minors", "minor_fixed", "minor_refuted", "minor_limits"} {
		if _, ok := payload[k]; ok {
			present++
		}
	}
	switch present {
	case 0:
	case 4:
		minors, errN := strconv.Atoi(payload["minors"])
		p.Minors = &minors
		err = errors.Join(err, errN, parseList(payload["minor_fixed"], &p.MinorFixed),
			parseList(payload["minor_refuted"], &p.MinorRefuted), parseList(payload["minor_limits"], &p.MinorLimits))
	default:
		err = errors.Join(err, errCriticMinorKeys)
	}
	return p, err
}

// parseList reads a stored JSON list; a JSON null reads as none, never nil.
func parseList(raw string, l *[]string) error {
	err := json.Unmarshal([]byte(raw), l)
	*l = nonNil(*l)
	return err
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
