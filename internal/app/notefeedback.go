package app

import (
	"cmp"
	"slices"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// ShownNote is one note delivered to the sessions of a card (F-0710).
type ShownNote struct {
	ID, Title string
	Active    bool
	Shown     int
	Read      bool     // a delivery of the card was read afterwards
	Contexts  []string // why it reached the agent, sorted, no repeats
}

// ShownNotes lists the notes this machine's delivery log gave to card id, the
// read ones first and then the most shown (F-0710). A delivery belongs to the
// card its session was bound to at that instant, else to the next one it binds
// (EntityAtOrNext). It only reads; a missing or unreadable log is no note.
func ShownNotes(cacheDir, repoDir, id string) ([]ShownNote, error) {
	id = domain.CanonicalID(id)
	b, err := cost.NewBinder(cacheDir, repoDir)
	if err != nil {
		return nil, err
	}
	sessions := b.Sessions(id)
	if len(sessions) == 0 {
		return nil, nil
	}
	seen := map[string]*ShownNote{}
	deliveries, _ := attributeUses(readNoteLog(cacheDir))
	for _, d := range deliveries {
		if !slices.Contains(sessions, d.Session) || b.EntityAtOrNext(d.Session, d.TS) != id {
			continue
		}
		note := domain.CanonicalID(d.Note)
		n := seen[note]
		if n == nil {
			n = &ShownNote{ID: note}
			seen[note] = n
		}
		n.Shown++
		n.Read = n.Read || d.Used
		if c := deliveryContext(d.noteDelivery); !slices.Contains(n.Contexts, c) {
			n.Contexts = append(n.Contexts, c)
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	for _, x := range notes {
		if n := seen[domain.CanonicalID(x.ID)]; n != nil {
			n.Title, n.Active = x.Title, x.State == domain.NoteActive
		}
	}
	var out []ShownNote
	for _, n := range seen {
		slices.Sort(n.Contexts)
		out = append(out, *n)
	}
	slices.SortFunc(out, func(x, y ShownNote) int {
		if x.Read != y.Read {
			if x.Read {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(y.Shown, x.Shown), cmp.Compare(x.ID, y.ID))
	})
	return out, nil
}

// deliveryContext is the recorded context of d, else path:<file> for an edit
// (the key F-0700 measures) and the channel for the others. The target of a
// bash delivery is a command line and may carry a token: it never leaves here.
func deliveryContext(d noteDelivery) string {
	switch {
	case d.Context != "":
		return d.Context
	case d.Channel == DeliveryEdit && d.Target != "":
		return "path:" + d.Target
	}
	return d.Channel
}
