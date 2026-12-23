package app

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// EpicNoteCut returns the notes to leave out of card id's suggestions, and the
// epic that says so (F-0717). Within an open epic, a note is cut when the
// newest standing feedback of a delivered sibling that cites it says noise and
// no sibling read it since, or, with no such feedback, when the two siblings
// that received it last did not read it. A note the card links itself stays.
// It only reads, and any error cuts nothing (N-0021).
func EpicNoteCut(cacheDir, repoDir, id string) (map[string]bool, string) {
	id = domain.CanonicalID(id)
	card, err := store.LoadFeature(repoDir, id)
	if err != nil || card.Parent == "" {
		return nil, ""
	}
	epic, err := store.LoadFeature(repoDir, card.Parent)
	if err != nil {
		return nil, ""
	}
	switch epic.State {
	case domain.StateImplemented, domain.StateDone, domain.StateRejected, domain.StateSuperseded:
		return nil, ""
	}
	log, err := loadNoteLog(cacheDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback)
	if err != nil {
		return nil, ""
	}

	known := map[string]bool{} // only the cards the log or an answer names are loaded
	sibling := func(other string) bool {
		is, ok := known[other]
		if !ok {
			f, err := store.LoadFeature(repoDir, other)
			is = err == nil && other != id && f.Parent == card.Parent &&
				(f.State == domain.StateImplemented || f.State == domain.StateDone)
			known[other] = is
		}
		return is
	}

	// A delivery with no session, or older than the first use line, has no
	// reading to measure: it does not count as received.
	var since time.Time
	lastUse := map[[2]string]time.Time{} // note, session
	for _, d := range log {
		if d.Channel == DeliveryUse {
			if since.IsZero() {
				since = d.TS
			}
			lastUse[[2]string{domain.CanonicalID(d.Note), d.Session}] = d.TS
		}
	}
	type receipt struct {
		at   time.Time // the last delivery
		read bool
	}
	got := map[string]map[string]*receipt{} // note, sibling
	readAt := map[string]time.Time{}        // note: the last read by a sibling
	for _, d := range log {
		if d.Channel != DeliveryContext || d.Session == "" || since.IsZero() || d.TS.Before(since) {
			continue
		}
		note, to := domain.CanonicalID(d.Note), domain.CanonicalID(d.Target)
		if !sibling(to) {
			continue
		}
		if got[note] == nil {
			got[note] = map[string]*receipt{}
		}
		r := got[note][to]
		if r == nil {
			r = &receipt{}
			got[note][to] = r
		}
		r.at = d.TS
		if u := lastUse[[2]string{note, d.Session}]; u.After(d.TS) {
			r.read = true
			if u.After(readAt[note]) {
				readAt[note] = u
			}
		}
	}

	latest := map[string]domain.Event{} // the standing answer of each sibling
	for _, ev := range events {
		if from := domain.CanonicalID(ev.EntityID); sibling(from) && !ev.At.Before(latest[from].At) {
			latest[from] = ev
		}
	}
	type said struct {
		at    time.Time
		noise bool
	}
	answer := map[string]said{}
	for _, ev := range latest {
		for _, side := range []string{"noise", "helped"} { // helped wins a tie
			for _, note := range strings.Split(ev.Payload[side], ",") {
				if note = domain.CanonicalID(note); note == "" {
					continue
				}
				prev, ok := answer[note]
				if !ok || ev.At.After(prev.at) || ev.At.Equal(prev.at) && side == "helped" {
					answer[note] = said{ev.At, side == "noise"}
				}
			}
		}
	}

	cut := map[string]bool{}
	for note, a := range answer {
		if a.noise && !readAt[note].After(a.at) {
			cut[note] = true
		}
	}
	for note, cards := range got {
		if _, cited := answer[note]; cited || len(cards) < 2 {
			continue
		}
		ids := make([]string, 0, len(cards))
		for c := range cards {
			ids = append(ids, c)
		}
		slices.SortFunc(ids, func(a, b string) int {
			return cmp.Or(cards[b].at.Compare(cards[a].at), cmp.Compare(a, b))
		})
		if !cards[ids[0]].read && !cards[ids[1]].read {
			cut[note] = true
		}
	}
	// Notes only: a runbook can be delivered and answered too, and is never cut.
	maps.DeleteFunc(cut, func(id string, _ bool) bool { return !strings.HasPrefix(id, "N-") })
	if len(cut) == 0 {
		return nil, ""
	}

	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, ""
	}
	confirmed, err := store.ConfirmedLinks(repoDir)
	if err != nil {
		return nil, ""
	}
	for _, own := range linkedTo(repoDir, id, realDocs(repoDir, id), false, notes, nil, nil, confirmed) {
		delete(cut, domain.CanonicalID(own))
	}
	return cut, epic.ID
}
