package app

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// noteHeldFile is an append-only ndjson at the cache root: the notes a point
// held by row 6 or 8 of the table. It is its own file: an older cerne reads the
// delivery log and the cut log as what it knows them to be (N-0134).
const noteHeldFile = "noteheld.ndjson"

// HeldNote is a note the table held at a point: the row, the score of row 8
// and the context its delivery would have had.
type HeldNote struct {
	ID      string
	Line    int
	Score   float64
	Context string
}

// heldRecord is one line of the file.
type heldRecord struct {
	TS      time.Time `json:"ts"`
	Card    string    `json:"card,omitempty"`
	Session string    `json:"session,omitempty"`
	Note    string    `json:"note"`
	Line    int       `json:"line"`
	Score   float64   `json:"score,omitempty"`
	Context string    `json:"context,omitempty"`
}

// RecordHeldNotes logs what a point of card held by rows 6 and 8, the score to
// two places. It swallows every error, like the other logs.
func RecordHeldNotes(cacheDir string, now time.Time, card, sess string, held []HeldNote) {
	var out []byte
	for _, h := range held {
		if h.Line != 6 && h.Line != 8 {
			continue
		}
		line, err := json.Marshal(heldRecord{now.UTC(), card, sess, h.ID, h.Line, NoteRow{Score: h.Score}.written().Score, h.Context})
		if err != nil {
			return
		}
		out = append(append(out, line...), '\n')
	}
	if len(out) > 0 {
		appendNDJSON(filepath.Join(cacheDir, noteHeldFile), out)
	}
}

// tableFor is the table of one point: notes are the ones it offers, off the
// ids an about: may hold (nil: every note), cards those in hand and here the
// path, command or prompt at hand. The words are read only when a score needs
// them.
func tableFor(repoDir string, notes []store.Note, off []string, cards []string, here string, covered map[string]bool, save bool) noteTable {
	ratings, err := noteRatings(repoDir, save)
	words := sync.OnceValue(func() func(store.Note) bool { return sharedSubject(repoDir, notes, cards, here) })
	return noteTable{
		covered: covered,
		off:     OffSubject(repoDir, off, func() []string { return cards }, here),
		ratings: ratings,
		rated:   err == nil,
		shares:  func(n store.Note) bool { f := words(); return f == nil || f(n) },
	}
}

// linkedBy are the ids that one of cards or its epic links. When that cannot be
// told, every one is, and told is false: a doubt holds no note (N-0021).
func linkedBy(repoDir string, cards, ids []string) (out map[string]bool, told bool) {
	rest := map[string][]string{}
	for _, id := range ids {
		rest[id] = nil
	}
	told = true
	for _, c := range cards {
		if err := dropLinked(repoDir, c, rest); err != nil {
			told = false
			clear(rest)
			break
		}
	}
	out = map[string]bool{}
	for _, id := range ids {
		if _, unlinked := rest[id]; !unlinked {
			out[id] = true
		}
	}
	return out, told
}

// HeldNotes are the notes of ids the table holds at a hook or at the prompt
// reminder, way saying which, cards being the ones the session works on, and
// the row of each of the others. Row 2 is exact in rows only at the prompt
// reminder, which records it. An id that is no note, such as a runbook's, is
// not held. Row 1 is the caller's: it passes no covered notes here.
func HeldNotes(repoDir string, ids []string, way NoteWay, cards []string, here string, save bool) (held []HeldNote, rows map[string]NoteRow) {
	var notes []store.Note
	for _, id := range ids {
		if n, err := store.LoadNote(repoDir, domain.CanonicalID(id)); err == nil {
			notes = append(notes, n)
		}
	}
	if len(notes) == 0 {
		return nil, nil
	}
	t := tableFor(repoDir, notes, ids, cards, here, nil, save)
	var byScore, all []string
	rows = map[string]NoteRow{}
	for _, n := range notes {
		all = append(all, n.ID)
		if v := t.decide(n, way, false); v.arrives {
			rows[n.ID] = v.row()
		} else {
			held = append(held, HeldNote{ID: n.ID, Line: v.line, Score: v.score})
			if v.line == 6 || v.line == 8 {
				byScore = append(byScore, n.ID)
			}
		}
	}
	// Row 2 reads the card's documents: a hook asks it only of what another row
	// holds, the prompt reminder of every note, once.
	ask := byScore
	if way == ByRequest {
		ask = all
	}
	if len(ask) == 0 {
		return held, rows
	}
	linked, told := linkedBy(repoDir, cards, ask)
	if way == ByRequest {
		used := termsUsed(repoDir, notes, cards)
		for _, id := range all {
			if told && linked[id] || used[id] && rows[id] != (NoteRow{}) {
				rows[id] = NoteRow{Line: 2}
			}
		}
	}
	return slices.DeleteFunc(held, func(h HeldNote) bool { return linked[h.ID] && slices.Contains(byScore, h.ID) }), rows
}

// termsUsed are the glossary terms of notes that one of cards uses, which row 2
// delivers. The cards are read only when a term is among notes; one that cannot
// be read uses none (N-0021).
func termsUsed(repoDir string, notes []store.Note, cards []string) map[string]bool {
	out := map[string]bool{}
	if !slices.ContainsFunc(notes, isTerm) {
		return out
	}
	for _, id := range cards {
		f, err := store.LoadFeature(repoDir, domain.CanonicalID(id))
		if err != nil {
			continue
		}
		text := termText(f, realDocs(repoDir, f.ID))
		for _, n := range notes {
			out[n.ID] = out[n.ID] || usesTerm(n, text)
		}
	}
	return out
}

// heldWhy is why a note is named as left out.
const heldWhy = "scored 3.5 or lower for this card"

// ringWays is the way of each ring of the neighbourhood.
var ringWays = map[string]NoteWay{"a": wayLink, "b": wayFile, "c": wayComponent, "d": wayText, "e": wayLink, "f": wayLink}

// ringContext is the context a delivery of that way is measured under.
func ringContext(way NoteWay, why string) string {
	switch way {
	case wayFile:
		return "path:" + strings.TrimPrefix(why, "edit:")
	case wayComponent:
		return "component:" + why
	case wayText:
		return byText
	}
	return ""
}

// packHeld is what the table holds back of the notes of a card, on each way
// that brought them.
type packHeld struct {
	table   noteTable
	waiting map[string]bool    // row 4: counted, not named
	scored  []scoredNote       // row 8, in the order met
	rows    map[string]NoteRow // of the ones offer let through
}

type scoredNote struct {
	HeldNote
	note   store.Note
	byPath bool // by a file or a component
}

// offer reads the table for n, brought by way, and keeps what it holds.
func (h *packHeld) offer(n store.Note, way NoteWay, linked bool, why string) noteVerdict {
	v := h.table.decide(n, way, linked)
	switch v.line {
	case 4:
		if h.waiting == nil {
			h.waiting = map[string]bool{}
		}
		h.waiting[n.ID] = true
	case 8:
		h.keep(n, v, way, why)
	}
	if v.arrives {
		if h.rows == nil {
			h.rows = map[string]NoteRow{}
		}
		h.rows[n.ID] = v.row()
	}
	return v
}

// keep records a note row 8 held.
func (h *packHeld) keep(n store.Note, v noteVerdict, way NoteWay, why string) {
	h.scored = append(h.scored, scoredNote{HeldNote{ID: n.ID, Line: v.line, Score: v.score, Context: ringContext(way, why)},
		n, way == wayFile || way == wayComponent})
}

// stamp puts on each item the row that let it through; none for the others.
func (h *packHeld) stamp(items []ContextItem) {
	for i := range items {
		items[i].NoteRow = h.rows[items[i].ID]
	}
}

// close is what row 8 held and no other way brought, listed being what came:
// the record of each, with its best score, and the ones to name, those a file
// or a component would bring that no edit or command will.
func (h *packHeld) close(listed []ContextItem) (left []LeftOut, held []HeldNote) {
	came := map[string]bool{}
	for _, it := range listed {
		came[it.ID] = true
	}
	at := map[string]int{}
	named := map[string]bool{}
	for _, s := range h.scored {
		if came[s.ID] {
			continue
		}
		if i, ok := at[s.ID]; !ok {
			at[s.ID] = len(held)
			held = append(held, s.HeldNote)
		} else if s.Score > held[i].Score {
			held[i] = s.HeldNote
		}
		noTime := !holdsAtMoment(s.note) || h.table.ratings[s.ID].rejected() && !isRule(s.note)
		if s.byPath && noTime && !named[s.ID] {
			named[s.ID] = true
			left = append(left, LeftOut{ID: s.ID, Title: s.note.Title, Why: heldWhy})
		}
	}
	return left, held
}

// LeftOutLine names the notes left out, the first leftOutIDs of them, and why;
// "" for none.
func LeftOutLine(left []LeftOut) string {
	if len(left) == 0 {
		return ""
	}
	var names []string
	for _, n := range left[:min(len(left), leftOutIDs)] {
		names = append(names, n.ID+" "+oneLine(n.Title))
	}
	line := strings.Join(names, "; ")
	if more := len(left) - len(names); more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	return fmt.Sprintf("Left out (%s): %s\n", heldWhy, line)
}

// CutList is what the start list of a card keeps of items, its index, by the
// table, cards being the ones in hand: the ones to name as left out, and what
// was held. items holds no covered note that nothing links.
func CutList(repoDir string, items []ContextItem, cards []string) (kept []ContextItem, left []LeftOut, held []HeldNote) {
	notes := map[string]store.Note{}
	var all []store.Note
	var ids []string
	for _, it := range items {
		if n, err := store.LoadNote(repoDir, it.ID); err == nil && it.Kind == "note" {
			notes[it.ID] = n
			all, ids = append(all, n), append(ids, it.ID)
		}
	}
	h := packHeld{table: tableFor(repoDir, all, ids, cards, "", nil, false)}
	for _, it := range items {
		n, isNote := notes[it.ID]
		linked := it.Ring == "a" || it.Ring == "e"
		if !isNote || h.offer(n, ringWays[it.Ring], linked, it.Why).arrives {
			kept = append(kept, it)
		}
	}
	left, held = h.close(kept)
	h.stamp(kept)
	used := termsUsed(repoDir, all, cards) // ring (e) is the package's alone
	for i := range kept {
		if used[kept[i].ID] {
			kept[i].NoteRow = NoteRow{Line: 2}
		}
	}
	return kept, left, held
}

// addOpenedHeld adds to seen the notes a point held from card id that its agent
// opened anyway, so the card may answer about them (F-0819). It adds them here
// and nowhere else: a held note is never in the record's shown notes. A log
// that cannot be read adds none.
func addOpenedHeld(cacheDir string, b *cost.Binder, log []noteDelivery, id string, sessions []string, seen map[string]*ShownNote) {
	since := b.FirstBind(id).Add(-beforeFirstBind)
	held, err := decodeLines(filepath.Join(cacheDir, noteHeldFile), since, func(h heldRecord) bool { return h.Note != "" })
	if err != nil || len(held) == 0 {
		return
	}
	mine := func(named, session string, at time.Time) bool {
		return slices.Contains(sessions, session) && cardOf(b, named, session, "", at) == id
	}
	read := map[string]bool{}
	reads, _ := decodeLines(filepath.Join(cacheDir, readLogFile), since, loggedRead)
	for _, r := range reads {
		if r.Actor == "agent" && mine("", r.Session, r.TS) {
			read[domain.CanonicalID(r.ID)] = true
		}
	}
	for _, d := range log { // note show leaves only a use line
		if d.Channel == DeliveryUse && mine("", d.Session, d.TS) {
			read[domain.CanonicalID(d.Note)] = true
		}
	}
	for _, h := range held {
		note := domain.CanonicalID(h.Note)
		if !read[note] || !mine(h.Card, h.Session, h.TS) {
			continue
		}
		if seen[note] == nil {
			seen[note] = &ShownNote{ID: note, Read: true, Contexts: []string{cmp.Or(h.Context, "link")}}
		}
	}
}
