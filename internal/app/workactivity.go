package app

import (
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// WorkActivity is what the Activity screen says of one active work beyond its
// own fields (F-0835).
type WorkActivity struct {
	Cards []ActivityCard `json:"cards"`
	// LastSignal is the newest sign of life on this machine, nil with none;
	// Working says it is less than continuingFor old.
	LastSignal *time.Time `json:"last_signal,omitempty"`
	Working    bool       `json:"working"`
	LastEntry  *LastEntry `json:"last_entry,omitempty"`
	// Handoff is the pending HO- someone may take: absent while the session
	// that recorded it goes on working (SessionContinues).
	Handoff string `json:"handoff,omitempty"`
}

// ActivityCard is one card a work drives.
type ActivityCard struct {
	ID    string              `json:"id"`
	Title string              `json:"title"`
	State domain.FeatureState `json:"state"`
}

// LastEntry is the newest entry of a work's journal.
type LastEntry struct {
	UTC  string `json:"utc"`
	Text string `json:"text"`
}

// ActivityOf is the activity of each active work of works, by id. signals are
// this machine's bindings (SessionSignals).
func ActivityOf(repoDir string, works []store.Work, signals []SessionSignal, now time.Time) (map[string]WorkActivity, error) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	pending, err := PendingHandoffs(repoDir)
	if err != nil {
		return nil, err
	}
	tree := newCardTree(features)
	own := WorkSessions(works, signals)
	out := map[string]WorkActivity{}
	for _, w := range works {
		if w.State != domain.WorkActive {
			continue
		}
		cards, cited := tree.cardsOf(w.Refs)
		a := WorkActivity{Cards: cards}
		if at := newestSignal(w, own[w.ID], signals, cited); !at.IsZero() {
			a.LastSignal, a.Working = &at, now.Sub(at) < continuingFor
		}
		log, err := store.LoadLog(repoDir, w.ID)
		if err != nil {
			return nil, err
		}
		if len(log) > 0 {
			e := log[len(log)-1]
			a.LastEntry = &LastEntry{UTC: e.UTC, Text: e.Text}
		}
		if h, ok := pending[w.ID]; ok && !SessionContinues(repoDir, w, h, now) {
			a.Handoff = h.ID
		}
		out[w.ID] = a
	}
	return out, nil
}

// newestSignal is the newest sign of life on w: of the bindings that are its
// own, and of the session that opened it while bound to a card w cites. That
// session bound to anything else has moved on. Zero with none.
func newestSignal(w store.Work, own, all []SessionSignal, cited map[string]bool) time.Time {
	var at time.Time
	for _, s := range own {
		if s.LastSignal.After(at) {
			at = s.LastSignal
		}
	}
	for _, s := range all {
		if w.Session != "" && s.Session == w.Session && cited[s.Entity] && s.LastSignal.After(at) {
			at = s.LastSignal
		}
	}
	return at
}

// cardTree finds cards and the cards that decompose them.
type cardTree struct {
	byID     map[string]store.Feature
	children map[string][]string
}

func newCardTree(features []store.Feature) cardTree {
	t := cardTree{map[string]store.Feature{}, map[string][]string{}}
	for _, f := range features {
		t.byID[f.ID] = f
		if f.Parent != "" {
			t.children[f.Parent] = append(t.children[f.Parent], f.ID)
		}
	}
	return t
}

// cardsOf is the cards refs drive, once each in the order of refs: a card with
// children gives way to them, and a rejected or superseded one is left out.
// cited is every card met on the way, those included.
func (t cardTree) cardsOf(refs []string) (cards []ActivityCard, cited map[string]bool) {
	cards, cited = []ActivityCard{}, map[string]bool{}
	var walk func(ids []string)
	walk = func(ids []string) {
		for _, id := range ids {
			id = domain.CanonicalID(id)
			f, ok := t.byID[id]
			if !ok || cited[id] {
				continue
			}
			cited[id] = true
			if kids := t.children[id]; len(kids) > 0 {
				walk(kids)
			} else if f.State != domain.StateRejected && f.State != domain.StateSuperseded {
				cards = append(cards, ActivityCard{ID: f.ID, Title: f.Title, State: f.State})
			}
		}
	}
	walk(refs)
	return cards, cited
}
