package app

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// contextWindow is how far back the context group looks (F-0717).
const contextWindow = 30 * 24 * time.Hour

// NoteRejection says which groups reject a note.
// Noise: at least one of them rejects it by a `noise` answer, not only because
// it was left unread (F-0743).
type NoteRejection struct{ Epic, Context, Noise bool }

// PackCut is what a task package takes from the delivered cards, the delivery
// log and the checks. The zero value holds nothing back.
type PackCut struct {
	// Cut are the notes of the linked bases a group of cards rejects (F-0743).
	Cut map[string]NoteRejection
	// Helped is, per note and component, whether it helped a delivered card
	// there: it comes first (F-0743).
	Helped map[NoteContext]bool
	// All holds nothing back by the table, and names what a component never
	// brings (--all).
	All bool
	// Covered are the notes a check enforces (CoveredNotes): only a link of the
	// card or its epic, or a glossary term it uses, brings them (F-0754).
	Covered map[string]bool
	// Linked is what the linked bases hold for the card, listed apart (F-0765).
	Linked *LinkedNotes
	// OwnNoise are the notes the card's own standing answer calls noise; only
	// the linked bases' lines leave for it (F-0765).
	OwnNoise map[string]bool

	judged bool // the table decides by the answers, the subjects and the scores
}

// table is the table the neighbourhood of card id passes.
func (c PackCut) table(repoDir, id string, notes []store.Note) noteTable {
	if !c.judged {
		return noteTable{covered: c.Covered, all: c.All}
	}
	return tableFor(repoDir, notes, nil, []string{id}, "", c.Covered, false)
}

// helpedIn is whether the note helped a delivered card that got it by component.
func (c PackCut) helpedIn(note, component string) bool {
	return c.Helped[NoteContext{Note: note, Context: "component:" + component}]
}

// noteReceipt is one measurable context delivery of a note to a card.
type noteReceipt struct {
	note, card, context string
	at                  time.Time
	// read is the card's last read of the note, after any of its deliveries of
	// it, whatever the context; zero when it never read it.
	read time.Time
}

// noteAnswer is the standing feedback of one card.
type noteAnswer struct {
	at            time.Time
	noise, helped []string
	contexts      map[string][]string // note -> the contexts it was shown in
}

// PackNoteCut is what a task package of card id takes (F-0819): the table
// decides its notes, ring (c) is ordered by what helped there, and the lines of
// the linked bases keep the groups of F-0717. contexts are the ones of the
// notes by id; only a linked base's read the delivery log.
func PackNoteCut(cacheDir, repoDir, id string, contexts map[string]string, now time.Time) PackCut {
	id = domain.CanonicalID(id)
	linked := maps.Clone(contexts)
	maps.DeleteFunc(linked, func(note, _ string) bool {
		_, _, ok := domain.SplitQualifiedID(note)
		return !ok
	})
	var p PackCut
	if len(linked) > 0 {
		p = groupCut(cacheDir, repoDir, id, linked, now)
	}
	p.judged = true
	if events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback); err == nil { // else nothing comes first
		p.Helped = helpedByComponent(cardAnswers(events), otherDelivered(repoDir, id))
	}
	return p
}

// groupCut is what the groups of F-0717 decide of the notes contexts holds: the
// siblings under the open epic and the cards that got a note in its context.
// A group rejects a note when the newest standing feedback of its cards that
// cites it says noise and none of them read it since, or, with no such
// feedback, when the two that received it last did not read it. It only reads, and any error cuts nothing (N-0021).
func groupCut(cacheDir, repoDir, id string, contexts map[string]string, now time.Time) PackCut {
	id = domain.CanonicalID(id)
	card, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return PackCut{}
	}
	epic, err := openEpic(repoDir, card.Parent)
	if err != nil {
		return PackCut{}
	}
	// Only a file or a component groups cards of the project: a link says nothing
	// they have in common (F-0717, the owner's call).
	grouped := maps.Clone(contexts)
	maps.DeleteFunc(grouped, func(_, c string) bool {
		return !strings.HasPrefix(c, "path:") && !strings.HasPrefix(c, "component:")
	})
	receipts, answers, err := noteHistory(cacheDir, repoDir)
	if err != nil {
		return PackCut{}
	}
	other := otherDelivered(repoDir, id)
	cut := map[string]NoteRejection{}
	if epic != "" {
		cutByEpic(cut, receipts, answers, card.Parent, other)
	}
	if len(grouped) > 0 {
		cutByContext(cut, receipts, answers, grouped, now.Add(-contextWindow), other)
	}
	p := PackCut{OwnNoise: map[string]bool{}}
	for _, note := range answers[id].noise {
		p.OwnNoise[note] = true
	}
	// Notes only, a base's too: a runbook can be delivered and answered, and is
	// never cut.
	maps.DeleteFunc(cut, func(n string, _ NoteRejection) bool {
		if _, unqualified, ok := domain.SplitQualifiedID(n); ok {
			n = unqualified
		}
		return !strings.HasPrefix(n, "N-")
	})
	if len(cut) == 0 {
		return p
	}
	p.Cut = cut
	return p
}

// openEpic is the id of the epic parent names, "" with none or a closed one.
func openEpic(repoDir, parent string) (string, error) {
	if parent == "" {
		return "", nil
	}
	e, err := store.LoadFeature(repoDir, parent)
	if err != nil {
		return "", err
	}
	switch e.State {
	case domain.StateImplemented, domain.StateDone, domain.StateRejected, domain.StateSuperseded:
		return "", nil
	}
	return e.ID, nil
}

// deliveredCard is whether a card is another one, delivered, and its epic.
type deliveredCard struct {
	ok     bool
	parent string
}

// otherDelivered looks up the cards other than id, each loaded once: only the
// ones the log or an answer names are.
func otherDelivered(repoDir, id string) func(string) deliveredCard {
	known := map[string]deliveredCard{}
	return func(c string) deliveredCard {
		d, seen := known[c]
		if !seen {
			f, err := store.LoadFeature(repoDir, c)
			d = deliveredCard{err == nil && c != id && (f.State == domain.StateImplemented || f.State == domain.StateDone), f.Parent}
			known[c] = d
		}
		return d
	}
}

// cutByEpic adds to cut what the delivered siblings under parent reject.
func cutByEpic(cut map[string]NoteRejection, receipts []noteReceipt, answers map[string]noteAnswer, parent string, other func(string) deliveredCard) {
	sibling := func(c string) bool { d := other(c); return d.ok && d.parent == parent }
	for note, noise := range groupRejects(receipts, answers,
		func(r noteReceipt) bool { return sibling(r.card) },
		func(c string, _ noteAnswer, _ string) bool { return sibling(c) }) {
		cut[note] = NoteRejection{Epic: true, Noise: noise}
	}
}

// cutByContext adds to cut what the cards that got a note in its context of
// grouped, since from, reject.
func cutByContext(cut map[string]NoteRejection, receipts []noteReceipt, answers map[string]noteAnswer, grouped map[string]string, from time.Time, other func(string) deliveredCard) {
	for note, noise := range groupRejects(receipts, answers,
		func(r noteReceipt) bool {
			return r.context != "" && r.context == grouped[r.note] && !r.at.Before(from) && other(r.card).ok
		},
		func(c string, a noteAnswer, note string) bool {
			return grouped[note] != "" && !a.at.Before(from) && slices.Contains(a.contexts[note], grouped[note]) && other(c).ok
		}) {
		r := cut[note]
		r.Context, r.Noise = true, r.Noise || noise
		cut[note] = r
	}
}

// helpedByComponent are the notes that helped a delivered card, by the
// component that brought them.
func helpedByComponent(answers map[string]noteAnswer, other func(string) deliveredCard) map[NoteContext]bool {
	helped := map[NoteContext]bool{}
	for c, a := range answers {
		for _, note := range a.helped {
			for _, ctx := range a.contexts[note] {
				if strings.HasPrefix(ctx, "component:") && other(c).ok {
					helped[NoteContext{Note: note, Context: ctx}] = true
				}
			}
		}
	}
	return helped
}

// noteHistory reads the log and the events once: the receipts in time order and
// the standing answer of each card. A missing log has no receipt; a log or
// events that cannot be read are an error.
func noteHistory(cacheDir, repoDir string) ([]noteReceipt, map[string]noteAnswer, error) {
	log, err := loadNoteLog(cacheDir, DeliveryUse, DeliveryContext)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	events, err := store.ReadEventsOfType(repoDir, eventNoteFeedback)
	if err != nil {
		return nil, nil, err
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
	var receipts []noteReceipt
	read := map[[2]string]time.Time{} // note, card
	for _, d := range log {
		if d.Channel != DeliveryContext || d.Session == "" || since.IsZero() || d.TS.Before(since) {
			continue
		}
		r := noteReceipt{note: domain.CanonicalID(d.Note), card: domain.CanonicalID(d.Target), context: d.Context, at: d.TS}
		k := [2]string{r.note, r.card}
		if u := lastUse[[2]string{r.note, d.Session}]; u.After(d.TS) && u.After(read[k]) {
			read[k] = u
		}
		receipts = append(receipts, r)
	}
	// Read is per card: set before a group drops any of its receipts.
	for i, r := range receipts {
		receipts[i].read = read[[2]string{r.note, r.card}]
	}
	return receipts, cardAnswers(events), nil
}

// cardAnswers is the standing answer of each card about the notes it was
// shown: the newest one (F-0710) among events. Unreadable contexts are none.
func cardAnswers(events []domain.Event) map[string]noteAnswer {
	latest := map[string]domain.Event{}
	for _, ev := range events {
		if from := domain.CanonicalID(ev.EntityID); ev.Type == eventNoteFeedback && !ev.At.Before(latest[from].At) {
			latest[from] = ev
		}
	}
	answers := map[string]noteAnswer{}
	for from, ev := range latest {
		a := noteAnswer{at: ev.At, noise: canonicalList(ev.Payload["noise"]), helped: canonicalList(ev.Payload["helped"])}
		if json.Unmarshal([]byte(ev.Payload["contexts"]), &a.contexts) != nil {
			a.contexts = nil // none recorded: no context counts
		}
		answers[from] = a
	}
	return answers
}

// canonicalList is the note ids of a comma list, in canonical form.
func canonicalList(list string) []string {
	var out []string
	for _, n := range strings.Split(list, ",") {
		if n = domain.CanonicalID(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// groupRejects is the rule of one group (F-0717): receives says whether a
// receipt counts in it, and answered whether card c's answer on note does. The
// value of a rejected note says a `noise` answer rejects it (F-0743).
func groupRejects(receipts []noteReceipt, answers map[string]noteAnswer,
	receives func(noteReceipt) bool, answered func(c string, a noteAnswer, note string) bool) map[string]bool {
	type got struct {
		at   time.Time // the last delivery
		read bool
	}
	cards := map[string]map[string]*got{} // note, card
	readAt := map[string]time.Time{}      // note: the last read by the group
	for _, r := range receipts {
		if !receives(r) {
			continue
		}
		if cards[r.note] == nil {
			cards[r.note] = map[string]*got{}
		}
		g := cards[r.note][r.card]
		if g == nil {
			g = &got{}
			cards[r.note][r.card] = g
		}
		g.at = r.at
		if !r.read.IsZero() {
			g.read = true
			if r.read.After(readAt[r.note]) {
				readAt[r.note] = r.read
			}
		}
	}

	type said struct {
		at    time.Time
		noise bool
	}
	newest := map[string]said{}
	for c, a := range answers {
		for _, side := range []struct {
			notes []string
			noise bool
		}{{a.noise, true}, {a.helped, false}} {
			for _, note := range side.notes {
				if !answered(c, a, note) {
					continue
				}
				prev, ok := newest[note]
				if !ok || a.at.After(prev.at) || a.at.Equal(prev.at) && !side.noise { // helped wins a tie
					newest[note] = said{a.at, side.noise}
				}
			}
		}
	}

	out := map[string]bool{}
	for note, s := range newest {
		if s.noise && !readAt[note].After(s.at) {
			out[note] = true
		}
	}
	for note, by := range cards {
		if _, cited := newest[note]; cited || len(by) < 2 {
			continue
		}
		ids := slices.SortedFunc(maps.Keys(by), func(a, b string) int {
			return cmp.Or(by[b].at.Compare(by[a].at), cmp.Compare(a, b))
		})
		if !by[ids[0]].read && !by[ids[1]].read {
			out[note] = false
		}
	}
	return out
}

// leftOutIDs caps the ids a left-out line names.
const leftOutIDs = 10

// NamedIDs is the first ten of ids, and how many it does not name.
func NamedIDs(ids []string) string {
	n := min(len(ids), leftOutIDs)
	out := strings.Join(ids[:n], ", ")
	if len(ids) > n {
		out += fmt.Sprintf(" and %d more", len(ids)-n)
	}
	return out
}

// NoteCut is what the groups cut of the notes contexts holds.
func NoteCut(cacheDir, repoDir, id string, contexts map[string]string, now time.Time) (map[string]NoteRejection, string) {
	return groupCut(cacheDir, repoDir, id, contexts, now).Cut, ""
}
