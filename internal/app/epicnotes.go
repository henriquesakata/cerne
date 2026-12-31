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

// PackCut is what a task package takes from the delivery log and the answers
// (F-0743): the rejections, the card's open epic and, per note and component,
// whether it helped a delivered card there. The zero value changes nothing.
type PackCut struct {
	Cut    map[string]NoteRejection
	Epic   string
	Helped map[NoteContext]bool
	// All holds no note back for its moment (F-0799).
	All bool
	// Covered are the notes a check enforces (CoveredNotes): only a link of the
	// card or its epic, or a glossary term it uses, brings them (F-0754).
	Covered map[string]bool
	// Linked is what the linked bases hold for the card, listed apart (F-0765).
	Linked *LinkedNotes
	// OwnNoise are the notes the card's own standing answer calls noise; only
	// the linked bases' lines leave for it (F-0765).
	OwnNoise map[string]bool
	// Rejected are the notes not offered on their own, each with the cards
	// that called it noise (RejectedNotes, F-0815).
	Rejected map[string][]string
	// OffSubject are the notes an about: condition holds back from the card
	// (F-0816): only a link or a glossary term brings them.
	OffSubject map[string]bool
}

// Waits reports an item of TaskIndex that comes at its moment, when its file is
// edited or its command runs, and not by the component it shares with the card
// (F-0799): one that already helped a delivered card there comes by it.
func (c PackCut) Waits(it ContextItem) bool {
	return it.moment && !c.helpedIn(it.ID, it.Why)
}

// noise reports a note rings (b) to (d) do not offer: a `noise` answer rejects
// it in a group (F-0743), or it is rejected (F-0815).
func (c PackCut) noise(note string) bool { return c.Cut[note].Noise || c.Rejected[note] != nil }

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

// NoteCut returns the notes to leave out of card id's suggestions, and the
// card's epic (F-0717). Two groups of delivered cards decide, each alone: the
// siblings, while the epic is open; and, for a note whose context in contexts is
// a file or a component, the cards of the project that got it in that context in
// the last contextWindow. A group rejects a note when the newest standing feedback of
// its cards that cites it says noise and none of them read it since, or, with
// no such feedback, when the two that received it last did not read it. A note
// the card links itself stays, and only notes are cut. It only reads, and any
// error cuts nothing (N-0021).
func NoteCut(cacheDir, repoDir, id string, contexts map[string]string, now time.Time) (map[string]NoteRejection, string) {
	p := groupCut(cacheDir, repoDir, id, contexts, now)
	return p.Cut, p.Epic
}

// PackNoteCut is NoteCut with what orders a package (F-0743), from one reading
// of the log and the events, and the notes not offered on their own (F-0815) or
// about another subject (F-0816), which need no card, epic or group.
func PackNoteCut(cacheDir, repoDir, id string, contexts map[string]string, now time.Time) PackCut {
	p := groupCut(cacheDir, repoDir, id, contexts, now)
	p.Rejected = RejectedNotes(repoDir, nil, func() string { return id }, false)
	p.OffSubject = OffSubject(repoDir, nil, func() []string { return []string{id} }, "")
	return p
}

// groupCut is PackNoteCut without the rejected notes: what the epic and the
// context groups decide.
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
	// A linked base's line may leave by the card's own answer alone.
	linked := false
	for note := range contexts {
		if _, _, ok := domain.SplitQualifiedID(note); ok {
			linked = true
		}
	}
	if epic == "" && len(grouped) == 0 && !linked {
		return PackCut{}
	}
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
	p := PackCut{Helped: helpedByComponent(answers, other), OwnNoise: map[string]bool{}}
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
	if err := keepLinked(repoDir, id, cut); err != nil {
		return PackCut{}
	}
	p.Cut, p.Epic = cut, epic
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

// keepLinked takes out of cut the notes card id links itself.
func keepLinked(repoDir, id string, cut map[string]NoteRejection) error {
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return err
	}
	confirmed, err := store.ConfirmedLinks(repoDir)
	if err != nil {
		return err
	}
	for _, own := range linkedTo(repoDir, id, realDocs(repoDir, id), false, notes, nil, nil, confirmed) {
		delete(cut, domain.CanonicalID(own))
	}
	return nil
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

// NotServedBy names whom the notes a cut left out did not serve: the groups
// that reject them, epic being the open epic's id.
func NotServedBy(groups NoteRejection, epic string) string {
	switch {
	case !groups.Context:
		return "the delivered cards of epic " + epic
	case !groups.Epic:
		return "the delivered cards that got them in the same context"
	}
	return "the delivered cards of epic " + epic + " or those that got them in the same context"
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
