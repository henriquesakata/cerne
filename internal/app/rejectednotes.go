package app

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RejectedWhy is why a rejected note is not offered on its own (F-0815).
const RejectedWhy = "two cards called it noise and none was helped"

// rejectedAt is how many delivered cards calling a note noise reject it.
const rejectedAt = 2

// RejectedNotes are the notes not offered on their own (F-0815), each with the
// cards that called it noise: the active notes that two delivered cards or more
// answered noise for since their last change, and that no delivered card says
// helped. A note of every card and a glossary term are never rejected, nor what
// card() or its epic links. among narrows the notes asked about, nil being all;
// card may be nil. It only reads, and any error rejects nothing (N-0021).
//
// The note changes are read only when the answers leave a candidate, so a hook
// that has none pays for the answers alone.
func RejectedNotes(repoDir string, among []string, card func() string) map[string][]string {
	events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback)
	if err != nil {
		return nil
	}
	asked := map[string]bool{}
	for _, n := range among {
		asked[domain.CanonicalID(n)] = true
	}
	// A linked base's notes keep the rules of today.
	ours := func(n string) bool { return strings.HasPrefix(n, "N-") && (among == nil || asked[n]) }
	answers := cardAnswers(events)
	noise := map[string][]string{} // note -> the cards
	for c, a := range answers {
		for _, n := range a.noise {
			if ours(n) && !slices.Contains(noise[n], c) {
				noise[n] = append(noise[n], c)
			}
		}
	}
	maps.DeleteFunc(noise, func(_ string, cards []string) bool { return len(cards) < rejectedAt })
	if len(noise) == 0 {
		return nil
	}

	known := map[string]bool{} // only the cards an answer about a candidate names are loaded
	delivered := func(c string) bool {
		d, seen := known[c]
		if !seen {
			f, err := store.LoadFeature(repoDir, c)
			d = err == nil && (f.State == domain.StateImplemented || f.State == domain.StateDone)
			known[c] = d
		}
		return d
	}
	for c, a := range answers {
		for _, n := range a.helped {
			if noise[n] != nil && delivered(c) {
				delete(noise, n)
			}
		}
	}
	// The cards first by the answers alone, then since the last change.
	since := func(changed map[string]time.Time) {
		for n, cards := range noise {
			cards = slices.DeleteFunc(cards, func(c string) bool { return !delivered(c) || !answers[c].at.After(changed[n]) })
			if noise[n] = cards; len(cards) < rejectedAt {
				delete(noise, n)
			}
		}
	}
	since(nil)
	if len(noise) == 0 {
		return nil
	}
	changed, err := noteChanges(repoDir)
	if err != nil {
		return nil
	}
	since(changed)
	for n, cards := range noise {
		note, err := store.LoadNote(repoDir, n)
		if err != nil || note.State != domain.NoteActive || holdsAlways(note) || slices.Contains(note.Components, domain.GlossaryComponent) {
			delete(noise, n)
			continue
		}
		slices.Sort(cards)
	}
	if len(noise) == 0 || card == nil {
		return noise
	}
	if err := dropLinked(repoDir, card(), noise); err != nil {
		return nil
	}
	return noise
}

// noteChanges is when each note last changed what it says or when it shows up:
// its text or title, gist, conditions or components. An erratum, a link, a
// review or a candidate mark is no such change.
func noteChanges(repoDir string) (map[string]time.Time, error) {
	events, err := store.ReadEventsOfPrefix(repoDir, "note.")
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for _, ev := range events {
		switch ev.Type {
		case "note.edited", "note.gist", "note.when":
		case "note.retagged": // the facets alone move nothing
			if before, told := ev.Payload["components_before"]; told && before == ev.Payload["components"] {
				continue
			}
		default:
			continue
		}
		if n := domain.CanonicalID(ev.EntityID); ev.At.After(out[n]) {
			out[n] = ev.At
		}
	}
	return out, nil
}

// dropLinked takes out of notes what card id or its epic links; "" or a card
// that does not exist links nothing.
func dropLinked(repoDir, id string, rejected map[string][]string) error {
	if id == "" {
		return nil
	}
	f, err := store.LoadFeature(repoDir, domain.CanonicalID(id))
	if err != nil {
		return err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return err
	}
	confirmed, err := store.ConfirmedLinks(repoDir)
	if err != nil {
		return err
	}
	for _, owner := range []string{f.ID, f.Parent} {
		if owner == "" {
			continue
		}
		for _, n := range linkedTo(repoDir, owner, realDocs(repoDir, owner), false, notes, nil, nil, confirmed) {
			delete(rejected, domain.CanonicalID(n))
		}
	}
	return nil
}
