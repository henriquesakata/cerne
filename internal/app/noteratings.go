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
	"sync"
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
// 2: noise before the moment does not reject (F-0825); 3: a star is worth 6
// (F-0824).
const ratingsRule = "3"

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
	notes, err := countRatings(repoDir, rejectedAt)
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
	card     string
	at       time.Time
	contexts []string // what brought the note, for an answer
}

// ratingEvents is what the events say of each note, before the notes' changes.
type ratingEvents struct {
	helped         map[string]int
	starred        map[string]int // of helped
	noise, uncited map[string][]heard
}

// countRatings reads the answers and what each card got, leaving out a note
// fewer than leastNoise cards called noise. The changes of the notes are read
// only when they can change a row.
func countRatings(repoDir string, leastNoise int) (map[string]noteRating, error) {
	// One pass over the log: a hook pays this after each write (F-0819).
	events, err := store.ReadEventsOfKinds(repoDir, eventNoteFeedback, domain.EventCardUsage, "note.")
	if err != nil {
		return nil, err
	}
	said, err := readRatingEvents(repoDir, events)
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
	few(said.noise, leastNoise)
	few(said.uncited, uncitedAt)
	var changed map[string]time.Time
	if len(said.noise)+len(said.uncited) > 0 {
		changed = noteChanges(events)
	}
	out := map[string]noteRating{}
	for n, h := range said.helped {
		out[n] = noteRating{Helped: h, Starred: said.starred[n]}
	}
	for n, cards := range said.noise {
		out[n] = addNoise(repoDir, n, out[n], cards, changed[n])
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

// addNoise is r with the cards that called note id noise since its last change,
// and which of them did so before its moment. A note that cannot be read has
// none.
func addNoise(repoDir, id string, r noteRating, cards []heard, changed time.Time) noteRating {
	n, _ := store.LoadNote(repoDir, id)
	for _, c := range cards {
		if !c.at.After(changed) {
			continue
		}
		r.Noise = append(r.Noise, c.card)
		if beforeMoment(n, c.contexts) {
			r.Early = append(r.Early, c.card)
		}
	}
	slices.Sort(r.Noise)
	slices.Sort(r.Early)
	return r
}

// readRatingEvents is the standing answers of the delivered cards about the
// project's notes, and the notes each got and cited neither way.
func readRatingEvents(repoDir string, events []domain.Event) (ratingEvents, error) {
	said := ratingEvents{map[string]int{}, map[string]int{}, map[string][]heard{}, map[string][]heard{}}
	answers, got := cardAnswers(events), cardGot(events)
	delivered, unread := deliveredAmong(repoDir, slices.Collect(maps.Keys(answers)))
	// A linked base's notes keep the rules of today.
	ours := func(n string) bool { return strings.HasPrefix(n, "N-") }
	for c, a := range answers {
		if !delivered[c] {
			continue
		}
		for _, n := range slices.Compact(slices.Sorted(slices.Values(a.helped))) {
			if ours(n) {
				said.helped[n]++
			}
		}
		for _, n := range slices.Compact(slices.Sorted(slices.Values(a.star))) {
			if ours(n) {
				said.starred[n]++
			}
		}
		for _, n := range slices.Compact(slices.Sorted(slices.Values(a.noise))) {
			if ours(n) {
				said.noise[n] = append(said.noise[n], heard{c, a.at, a.contexts[n]})
			}
		}
		for n, at := range got[c] {
			if ours(n) && !slices.Contains(a.helped, n) && !slices.Contains(a.noise, n) {
				said.uncited[n] = append(said.uncited[n], heard{card: c, at: at})
			}
		}
	}
	return said, unread
}

// cardGot is, per card, the notes the record of its complete says it was shown
// (F-0721), each with the last time one did.
func cardGot(events []domain.Event) map[string]map[string]time.Time {
	out := map[string]map[string]time.Time{}
	for _, ev := range events {
		if ev.Type != domain.EventCardUsage {
			continue
		}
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
	return out
}

// deliveredAmong says which of cards are implemented or done; the error is of a
// card that cannot be read, whose answer may be the one that frees a note. The
// files are read a few at a time: a hook pays this, and opening them one by one
// is what costs (F-0819).
func deliveredAmong(repoDir string, cards []string) (map[string]bool, error) {
	features, errs := make([]store.Feature, len(cards)), make([]error, len(cards))
	var wg sync.WaitGroup
	free := make(chan struct{}, 8)
	for i, c := range cards {
		free <- struct{}{}
		wg.Go(func() {
			features[i], errs[i] = store.LoadFeature(repoDir, c)
			<-free
		})
	}
	wg.Wait()
	delivered := map[string]bool{}
	var unread error
	for i, c := range cards {
		switch f, err := features[i], errs[i]; {
		case err == nil:
			delivered[c] = f.State == domain.StateImplemented || f.State == domain.StateDone
		case !errors.Is(err, store.ErrNotFound):
			unread = err
		}
	}
	return delivered, unread
}

// noteChanges is when each note last changed what it says or when it shows up:
// its text or title, gist, conditions or components. An erratum, a link, a
// review or a candidate mark is no such change.
func noteChanges(events []domain.Event) map[string]time.Time {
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
	return out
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
