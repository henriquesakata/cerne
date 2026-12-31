package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// RejectedWhy is why a rejected note is not offered on its own (F-0815).
const RejectedWhy = "two cards called it noise and none was helped"

// rejectedAt is how many delivered cards calling a note noise reject it.
const rejectedAt = 2

// rejectedFile keeps the rejected notes of a commit of the backend, in the
// project cache.
const rejectedFile = "rejected-notes.json"

// rejectedRule names the rule that counted. Change it with the rule: another
// cerne on the machine reads the same file.
const rejectedRule = "1"

type rejectedCache struct {
	Key   string              `json:"key"`
	Notes map[string][]string `json:"notes"`
}

// RejectedNotes are the notes not offered on their own (F-0815), each with the
// cards that called it noise: the active notes that two delivered cards or more
// answered noise for since their last change, and that no delivered card says
// helped. A note of every card and a glossary term are never rejected, nor what
// card() or its epic links. among narrows the notes asked about, nil being all;
// card may be nil. Any error rejects nothing (N-0021).
//
// The answer is kept while the backend stays at the same commit: a hook asks on
// every edit, in a process of its own. Only save writes it.
func RejectedNotes(repoDir string, among []string, card func() string, save bool) map[string][]string {
	all, err := cachedRejected(repoDir, save)
	if err != nil {
		return nil
	}
	if among != nil {
		asked := map[string][]string{}
		for _, n := range among {
			if n = domain.CanonicalID(n); all[n] != nil {
				asked[n] = all[n]
			}
		}
		all = asked
	}
	if len(all) == 0 || card == nil {
		return all
	}
	if err := dropLinked(repoDir, card(), all); err != nil {
		return nil
	}
	return all
}

func cachedRejected(repoDir string, save bool) (map[string][]string, error) {
	dir := filepath.Dir(repoDir)
	head, headErr := gitback.HeadSHA(repoDir)
	// The size tells an answer written and not committed yet, or dropped.
	key := fmt.Sprintf("%s %s %d", rejectedRule, head, store.EventsSize(repoDir))
	if headErr == nil {
		var c rejectedCache
		if data, err := os.ReadFile(filepath.Join(dir, rejectedFile)); err == nil && json.Unmarshal(data, &c) == nil && c.Key == key {
			return c.Notes, nil
		}
	}
	notes, err := countRejected(repoDir)
	if err != nil {
		return nil, err
	}
	if save && headErr == nil {
		if data, err := json.Marshal(rejectedCache{key, notes}); err == nil {
			_ = project.WriteFileAtomic(dir, rejectedFile, data) // the next one counts again
		}
	}
	return notes, nil
}

// countRejected reads the answers and the changes. The changes are read only
// when the answers leave a candidate.
func countRejected(repoDir string) (map[string][]string, error) {
	events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback)
	if err != nil {
		return nil, err
	}
	// A linked base's notes keep the rules of today.
	ours := func(n string) bool { return strings.HasPrefix(n, "N-") }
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
		return nil, nil
	}

	var unread error // of a card: its answer may be the one that frees a note
	delivered := deliveredLookup(repoDir, &unread)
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
	if unread != nil || len(noise) == 0 {
		return nil, unread
	}
	changed, err := noteChanges(repoDir)
	if err != nil {
		return nil, err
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
	return noise, nil
}

// deliveredLookup looks up whether a card is delivered, each loaded once: only
// the ones an answer about a candidate names are. A card that is not there is
// not; one that cannot be read is told in unread.
func deliveredLookup(repoDir string, unread *error) func(string) bool {
	known := map[string]bool{}
	return func(c string) bool {
		d, seen := known[c]
		if !seen {
			f, err := store.LoadFeature(repoDir, c)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				*unread = err
			}
			d = err == nil && (f.State == domain.StateImplemented || f.State == domain.StateDone)
			known[c] = d
		}
		return d
	}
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
	comps := map[string]string{}
	for _, ev := range events {
		switch ev.Type {
		case "note.edited", "note.content_edited", "note.gist", "note.when": // the second is an edit in the UI
		case "note.retagged":
			if !movedComponents(ev, comps) {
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

// movedComponents reports whether a note.retagged changed the components, and
// keeps in comps the last ones told. An older cerne does not say the ones
// before: the event before it does, and with none it is taken as a change.
func movedComponents(ev domain.Event, comps map[string]string) bool {
	before, told := ev.Payload["components_before"]
	if !told {
		before, told = comps[ev.EntityID]
	}
	comps[ev.EntityID] = ev.Payload["components"]
	return !told || before != ev.Payload["components"]
}

// dropLinked takes out of notes what card id or its epic links; "" or a card
// that does not exist links nothing.
func dropLinked(repoDir, id string, rejected map[string][]string) error {
	if id == "" {
		return nil
	}
	f, err := store.LoadFeature(repoDir, domain.CanonicalID(id))
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var notes []store.Note
	for n := range rejected {
		note, err := store.LoadNote(repoDir, n)
		if err != nil {
			return err
		}
		notes = append(notes, note)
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
