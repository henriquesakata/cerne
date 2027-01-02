package app

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// NotesHistory is the active notes week by week (F-0737), rebuilt from what
// the backend already holds: nothing is written and no git history is read.
type NotesHistory struct {
	Weeks []NotesWeek `json:"weeks"`
	// AnswersSince is the Monday of the project's first card answer, "" with
	// none: what is before it is not "no answer".
	AnswersSince string `json:"answers_since"`
	// TopHelped and TopNoise are the notes to look at, of the report's period
	// (F-0817).
	TopHelped []NoteRank `json:"top_helped"`
	TopNoise  []NoteRank `json:"top_noise"`
}

// NoteRank is an active note and on how many cards it helped and was noise.
type NoteRank struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Helped int    `json:"helped"`
	Noise  int    `json:"noise"`
	// Starred is of Helped, the cards that gave it a star (F-0824).
	Starred int `json:"starred,omitempty"`
}

// NotesWeek is one week, from its Monday (UTC): the notes active at its end,
// those that entered and left in it, and the characters of the active ones'
// text. Chars is null when one of those texts does not open.
type NotesWeek struct {
	Start  string `json:"start"`
	Active int    `json:"active"`
	In     int    `json:"in"`
	Out    int    `json:"out"`
	Chars  *int   `json:"chars"`
	// Marks is the dreaming passes of the week and the accepts decided in it of
	// an earlier week's pass.
	Marks []NotesMark `json:"marks"`
	// Answers is null in a week no card answered.
	Answers *NotesAnswers `json:"answers"`
}

// NotesAnswers is the cards whose standing answer about their notes (F-0710)
// is of the week, in how many some note helped or was noise, and how many notes
// did each, a note once a card (F-0817).
type NotesAnswers struct {
	Cards       int `json:"cards"`
	Helped      int `json:"helped"`
	Noise       int `json:"noise"`
	HelpedNotes int `json:"helped_notes"`
	NoiseNotes  int `json:"noise_notes"`
}

// NotesMark is one of them. Accepted is all the pass had accepted on its own
// mark, and what was accepted that week on the other.
type NotesMark struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"` // sessions, or notes
	Pass     bool      `json:"pass"` // false: accepts only
	Accepted int       `json:"accepted"`
}

// noteSpan is when a note was active: [in, out), out zero while it still is.
type noteSpan struct {
	id      string
	in, out time.Time
}

// noteSpans reads each note's entry and exit from its events (every exit,
// retired, replaced or merged, is note.superseded); a note older than the log
// answers with its own dates.
func noteSpans(events []domain.Event, notes []store.Note) []noteSpan {
	in, out := map[string]time.Time{}, map[string]time.Time{}
	for _, e := range events {
		switch e.Type {
		case "note.created":
			in[e.EntityID] = e.At
		case "note.superseded":
			out[e.EntityID] = e.At
		}
	}
	spans := make([]noteSpan, 0, len(notes))
	for _, n := range notes {
		s := noteSpan{id: n.ID, in: in[n.ID], out: out[n.ID]}
		if s.in.IsZero() {
			s.in = n.CreatedAt
		}
		if s.out.IsZero() && n.State != domain.NoteActive {
			s.out = n.UpdatedAt
		}
		spans = append(spans, s)
	}
	return spans
}

// noteMarks is one mark per pass, and one per week and type for the accepts
// decided in a week other than their pass's, oldest first. A proposal's pass is
// the one the dreaming screens give it (F-0731).
func noteMarks(events []domain.Event, queue []store.DreamProposal) []NotesMark {
	// A lessons page (F-0752) changes no note.
	events = slices.DeleteFunc(slices.Clone(events), func(e domain.Event) bool { return e.Type == "dream.lessons_ingested" })
	groups := dreamGroups(events)
	passOf := dreamProposalPass(groups, queue)
	marks := make([]NotesMark, len(groups))
	for i, c := range groups {
		marks[i] = NotesMark{At: c[0].At, Kind: c.kind(), Pass: true}
	}
	type week struct {
		monday time.Time
		kind   string
	}
	later := map[week]NotesMark{}
	for _, p := range queue {
		if p.Status != store.DreamAccepted || p.Kind == dreamKindLessons {
			continue
		}
		kind := dreamOfSessions
		if p.From == store.DreamFromNotes {
			kind = dreamOfNotes
		}
		i, found := passOf[p.N]
		if found {
			marks[i].Accepted++
			if monday(p.DecidedAt).Equal(monday(marks[i].At)) {
				continue
			}
		}
		if p.DecidedAt.IsZero() {
			continue
		}
		key := week{monday(p.DecidedAt), kind}
		m, ok := later[key]
		if !ok || p.DecidedAt.Before(m.At) {
			m.At, m.Kind = p.DecidedAt, kind
		}
		m.Accepted++
		later[key] = m
	}
	marks = slices.AppendSeq(marks, maps.Values(later))
	slices.SortFunc(marks, func(a, b NotesMark) int { return cmp.Or(a.At.Compare(b.At), strings.Compare(a.Kind, b.Kind)) })
	return marks
}

// weekAnswers is the card answers by the Monday of their week, and the Monday
// of the first one the project ever gave.
func weekAnswers(events []domain.Event) (map[time.Time]*NotesAnswers, string) {
	var first time.Time
	for _, e := range events {
		if e.Type == eventNoteFeedback && (first.IsZero() || e.At.Before(first)) &&
			!onlyBaseNotes(append(canonicalList(e.Payload["helped"]), canonicalList(e.Payload["noise"])...)) {
			first = e.At
		}
	}
	weeks := map[time.Time]*NotesAnswers{}
	for _, a := range cardAnswers(events) {
		if onlyBaseNotes(append(slices.Clone(a.helped), a.noise...)) {
			continue
		}
		week := monday(a.at)
		w := weeks[week]
		if w == nil {
			w = &NotesAnswers{}
			weeks[week] = w
		}
		w.Cards++
		helped, noise := len(localOnce(a.helped)), len(localOnce(a.noise))
		w.HelpedNotes += helped
		w.NoiseNotes += noise
		w.Helped += min(helped, 1)
		w.Noise += min(noise, 1)
	}
	if first.IsZero() {
		return weeks, ""
	}
	return weeks, monday(first).Format(time.DateOnly)
}

// localOnce is the project's own notes of one side of an answer, each once.
func localOnce(ids []string) []string {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return !localNote(id) })
}

const (
	noteRankTop   = 5 // notes in each list
	noteRankCards = 2 // cards a note needs to be in one
)

// rankNotes fills the two lists from the standing answers given in
// [since, end): the active notes that helped on most cards, and those that were
// noise on most and on more than they helped. A card that said both counts on
// both sides, so countCards, where helped wins, does not serve.
func (h *NotesHistory) rankNotes(events []domain.Event, notes []store.Note, since, end time.Time) {
	counts := map[string]NoteRank{}
	for _, a := range cardAnswers(events) {
		if a.at.Before(since) || !a.at.Before(end) {
			continue
		}
		for _, id := range localOnce(a.helped) {
			c := counts[id]
			c.Helped++
			if slices.Contains(a.star, id) {
				c.Starred++
			}
			counts[id] = c
		}
		for _, id := range localOnce(a.noise) {
			c := counts[id]
			c.Noise++
			counts[id] = c
		}
	}
	var active []NoteRank
	for _, n := range notes {
		if c, ok := counts[n.ID]; ok && n.State == domain.NoteActive {
			c.ID, c.Title = n.ID, n.Title
			active = append(active, c)
		}
	}
	h.TopHelped = rankTop(active,
		func(r NoteRank) bool { return r.Helped >= noteRankCards },
		func(r NoteRank) (int, int) { return r.Helped, r.Noise })
	h.TopNoise = rankTop(active,
		func(r NoteRank) bool { return r.Noise >= noteRankCards && r.Noise > r.Helped },
		func(r NoteRank) (int, int) { return r.Noise, r.Helped })
}

// rankTop is the noteRankTop notes of a list, by its count; a tie goes to the
// one with the smaller opposite count, then by id.
func rankTop(all []NoteRank, in func(NoteRank) bool, sides func(NoteRank) (count, opposite int)) []NoteRank {
	out := []NoteRank{}
	for _, r := range all {
		if in(r) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b NoteRank) int {
		countA, oppositeA := sides(a)
		countB, oppositeB := sides(b)
		return cmp.Or(cmp.Compare(countB, countA), cmp.Compare(oppositeA, oppositeB), strings.Compare(a.ID, b.ID))
	})
	return out[:min(len(out), noteRankTop)]
}

// noteText is a note's text as dreamNoteText composes it, its errata apart so
// that a past week takes only those it already had.
type noteText struct{ body, errata string }

func readNoteText(repoDir, id string) *noteText {
	body, err := store.LoadNoteContent(repoDir, id)
	if err != nil {
		return nil
	}
	errata, err := store.LoadErrata(repoDir, id)
	if err != nil {
		return nil
	}
	return &noteText{withoutFrontmatter(body), withoutFrontmatter(errata)}
}

// chars is the size of the text up to the errata dated lastDay.
func (t noteText) chars(lastDay string) int {
	text := t.body
	if errata := strings.TrimSpace(store.ErrataUntil(t.errata, lastDay)); errata != "" {
		text += "\n\n" + errata
	}
	return utf8.RuneCountInString(text)
}

// notesHistory is the weeks of a period of days, from the first note on; nil
// under two of them.
func notesHistory(repoDir string, events []domain.Event, notes []store.Note, today time.Time, days int) (*NotesHistory, error) {
	spans := noteSpans(events, notes)
	queue, err := store.LoadDreamProposals(repoDir)
	if err != nil {
		return nil, err
	}
	marks := noteMarks(events, queue)
	cols := dashWeeks(today, days)
	answers, since := weekAnswers(events)
	h := &NotesHistory{Weeks: []NotesWeek{}, AnswersSince: since}
	texts := map[string]*noteText{} // each note read once, nil if it does not open
	read := func(id string) *noteText {
		t, done := texts[id]
		if !done {
			t = readNoteText(repoDir, id)
			texts[id] = t
		}
		return t
	}
	for i := range cols.n {
		start := cols.first.AddDate(0, 0, 7*i)
		end := start.AddDate(0, 0, 7)
		within := func(at time.Time) bool { return !at.Before(start) && at.Before(end) }
		lastDay := end.AddDate(0, 0, -1).Format(time.DateOnly)
		if i == cols.n-1 {
			lastDay = "9999-12-31" // the running week reads the note as it is today
		}
		w := NotesWeek{Start: start.Format(time.DateOnly), Marks: []NotesMark{}, Answers: answers[start]}
		chars, unread, existed := 0, false, false
		for _, s := range spans {
			if !s.in.Before(end) {
				continue
			}
			existed = true
			if within(s.in) {
				w.In++
			}
			if !s.out.IsZero() && s.out.Before(end) {
				if within(s.out) {
					w.Out++
				}
				continue
			}
			w.Active++
			if t := read(s.id); t != nil {
				chars += t.chars(lastDay)
			} else {
				unread = true
			}
		}
		for _, m := range marks {
			if within(m.At) {
				w.Marks = append(w.Marks, m)
			}
		}
		if !existed {
			continue
		}
		if !unread {
			w.Chars = &chars
		}
		h.Weeks = append(h.Weeks, w)
	}
	if len(h.Weeks) < 2 {
		return nil, nil
	}
	return h, nil
}

// localNote reports a note id of this project, not of a linked base.
func localNote(id string) bool {
	_, _, linked := domain.SplitQualifiedID(id)
	return !linked
}

// onlyBaseNotes reports an answer about a linked base's notes alone, which is
// not in the project's series (F-0765).
func onlyBaseNotes(ids []string) bool { return len(ids) > 0 && !slices.ContainsFunc(ids, localNote) }
