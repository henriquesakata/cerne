package app

import (
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// NotesHistory is the active notes week by week (F-0737), rebuilt from what
// the backend already holds: nothing is written and no git history is read.
type NotesHistory struct {
	Weeks []NotesWeek `json:"weeks"`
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

// notesHistory is the weeks of a period of days, from the first note on; nil
// under two of them.
func notesHistory(repoDir string, events []domain.Event, notes []store.Note, today time.Time, days int) (*NotesHistory, error) {
	spans := noteSpans(events, notes)
	cols := dashWeeks(today, days)
	h := &NotesHistory{Weeks: []NotesWeek{}}
	sizes := map[string]*int{} // today's text of each note read, nil if it does not open
	size := func(id string) *int {
		n, read := sizes[id]
		if !read {
			if text, err := dreamNoteText(repoDir, id); err == nil {
				c := utf8.RuneCountInString(text)
				n = &c
			}
			sizes[id] = n
		}
		return n
	}
	for i := range cols.n {
		start := cols.first.AddDate(0, 0, 7*i)
		end := start.AddDate(0, 0, 7)
		within := func(at time.Time) bool { return !at.Before(start) && at.Before(end) }
		w := NotesWeek{Start: start.Format(time.DateOnly)}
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
			if n := size(s.id); n != nil {
				chars += *n
			} else {
				unread = true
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
