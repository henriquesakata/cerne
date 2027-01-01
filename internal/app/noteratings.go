package app

import (
	"encoding/json"
	"errors"
	"fmt"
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

// ratingsFile keeps the ratings of a commit of the backend, in the project
// cache. It is not the file an older cerne keeps its rejected notes in, which
// that one still reads.
const ratingsFile = "note-ratings.json"

// ratingsRule names the rule that counted. Change it with the rule: another
// cerne on the machine reads the same file.
const ratingsRule = "1"

type ratingsCache struct {
	Key   string                `json:"key"`
	Notes map[string]noteRating `json:"notes"`
}

// noteRatings is what the delivered cards say of each note of the project. An
// error means it cannot be told, and rows 6 and 8 of the table then hold
// nothing (N-0021).
//
// The answer is kept while the backend stays at the same commit: a hook asks on
// every edit, in a process of its own. Only save writes it.
func noteRatings(repoDir string, save bool) (map[string]noteRating, error) {
	dir := filepath.Dir(repoDir)
	head, headErr := gitback.HeadSHA(repoDir)
	// The size tells an answer written and not committed yet, or dropped.
	key := fmt.Sprintf("%s %s %d", ratingsRule, head, store.EventsSize(repoDir))
	if headErr == nil {
		var c ratingsCache
		if data, err := os.ReadFile(filepath.Join(dir, ratingsFile)); err == nil && json.Unmarshal(data, &c) == nil && c.Key == key {
			return c.Notes, nil
		}
	}
	notes, err := countRatings(repoDir)
	if err != nil {
		return nil, err
	}
	if save && headErr == nil {
		if data, err := json.Marshal(ratingsCache{key, notes}); err == nil {
			_ = project.WriteFileAtomic(dir, ratingsFile, data) // the next one counts again
		}
	}
	return notes, nil
}

// heard is one card and when it said, or got, something of a note.
type heard struct {
	card string
	at   time.Time
}

// ratingEvents is what the events say of each note, before the notes' changes.
type ratingEvents struct {
	helped         map[string]int
	noise, uncited map[string][]heard
}

// countRatings reads the answers and what each card got. The changes of the
// notes are read only when they can change a row.
func countRatings(repoDir string) (map[string]noteRating, error) {
	said, err := readRatingEvents(repoDir)
	if err != nil {
		return nil, err
	}
	few := func(h map[string][]heard, least int) {
		for n, cards := range h {
			if len(cards) < least {
				delete(h, n)
			}
		}
	}
	few(said.noise, rejectedAt)
	few(said.uncited, uncitedAt)
	var changed map[string]time.Time
	if len(said.noise)+len(said.uncited) > 0 {
		if changed, err = noteChanges(repoDir); err != nil {
			return nil, err
		}
	}
	out := map[string]noteRating{}
	for n, h := range said.helped {
		out[n] = noteRating{Helped: h}
	}
	for n, cards := range said.noise {
		r := out[n]
		for _, c := range cards {
			if c.at.After(changed[n]) {
				r.Noise = append(r.Noise, c.card)
			}
		}
		slices.Sort(r.Noise)
		out[n] = r
	}
	for n, cards := range said.uncited {
		r := out[n]
		for _, c := range cards {
			if c.at.After(changed[n]) {
				r.Uncited++
			}
		}
		out[n] = r
	}
	return out, nil
}

// readRatingEvents is the standing answers of the delivered cards about the
// project's notes, and the notes each got and cited neither way.
func readRatingEvents(repoDir string) (ratingEvents, error) {
	said := ratingEvents{map[string]int{}, map[string][]heard{}, map[string][]heard{}}
	events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback)
	if err != nil {
		return said, err
	}
	answers := cardAnswers(events)
	got, err := cardGot(repoDir)
	if err != nil {
		return said, err
	}
	var unread error // of a card: its answer may be the one that frees a note
	delivered := deliveredLookup(repoDir, &unread)
	// A linked base's notes keep the rules of today.
	ours := func(n string) bool { return strings.HasPrefix(n, "N-") }
	for c, a := range answers {
		if !delivered(c) {
			continue
		}
		for _, n := range slices.Compact(slices.Sorted(slices.Values(a.helped))) {
			if ours(n) {
				said.helped[n]++
			}
		}
		for _, n := range slices.Compact(slices.Sorted(slices.Values(a.noise))) {
			if ours(n) {
				said.noise[n] = append(said.noise[n], heard{c, a.at})
			}
		}
		for n, at := range got[c] {
			if ours(n) && !slices.Contains(a.helped, n) && !slices.Contains(a.noise, n) {
				said.uncited[n] = append(said.uncited[n], heard{c, at})
			}
		}
	}
	return said, unread
}

// cardGot is, per card, the notes the record of its complete says it was shown
// (F-0721), each with the last time one did.
func cardGot(repoDir string) (map[string]map[string]time.Time, error) {
	events, err := store.ReadEventsOfType(repoDir, domain.EventCardUsage)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]time.Time{}
	for _, ev := range events {
		var u CardUsage
		if json.Unmarshal([]byte(ev.Payload["record"]), &u) != nil {
			continue // a record that cannot be read got nothing
		}
		card := domain.CanonicalID(ev.EntityID)
		if out[card] == nil {
			out[card] = map[string]time.Time{}
		}
		for _, n := range u.Shown {
			if id := domain.CanonicalID(n.ID); ev.At.After(out[card][id]) {
				out[card][id] = ev.At
			}
		}
	}
	return out, nil
}

// RejectedBy are the cards that make row 6 of the table hold note n at its file
// or command: none when it does not, and none for a rule.
func RejectedBy(repoDir string, n store.Note) []string {
	if n.State != domain.NoteActive || holdsAlways(n) || isRule(n) || isTerm(n) {
		return nil
	}
	all, err := noteRatings(repoDir, false)
	if r := all[n.ID]; err == nil && r.rejected() {
		return r.Noise
	}
	return nil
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

// dropLinked takes out of held what card id or its epic links; "" or a card
// that does not exist links nothing.
func dropLinked(repoDir, id string, held map[string][]string) error {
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
	for n := range held {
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
			delete(held, domain.CanonicalID(n))
		}
	}
	return nil
}
