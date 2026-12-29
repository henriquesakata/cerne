package app

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// A promoted note says whose ids it cites (F-0791): in the base, a number of
// the project is another document.

// written is n as the base takes it: title, text, gist and questions with the
// ids marked; ids are the ones that got the mark.
func (p promotion) written(n promoted) (w promoted, ids []string) {
	mark := func(s string) string {
		out, _ := domain.OriginIDs(p.base.Name, s)
		return out
	}
	_, ids = domain.OriginIDs(p.base.Name, strings.Join(append([]string{n.Title, n.body, n.Gist}, n.Questions...), "\n"))
	w = n
	w.Title, w.body, w.Gist, w.Questions = mark(n.Title), mark(n.body), mark(n.Gist), nil
	for _, q := range n.Questions {
		w.Questions = append(w.Questions, mark(q))
	}
	return w, ids
}

// similarEither are the base's notes like the title as it is here or as it will
// be written: the mark adds words, and a base may hold either.
func similarEither(notes []store.Note, here, written string) []store.Note {
	out := similarNotes(notes, written, nil)
	for _, o := range similarNotes(notes, here, nil) {
		if !slices.ContainsFunc(out, func(s store.Note) bool { return s.ID == o.ID }) {
			out = append(out, o)
		}
	}
	return out
}

// unlike are the parts in which note target of the base says something else
// than n. One made before the ids were marked says the same as n unmarked.
func (p promotion) unlike(baseRepo string, target store.Note, n promoted) ([]string, error) {
	w, _ := p.written(n)
	diff, err := differences(baseRepo, target, w)
	if err != nil || len(diff) == 0 {
		return nil, err
	}
	if old, err := differences(baseRepo, target, n); err != nil || len(old) == 0 {
		return nil, err
	}
	return diff, nil
}

// refuseTooLong adds the lines of the new note that the mark takes past the cap.
func refuseTooLong(row *PromoteRow, w promoted) {
	if n := utf8.RuneCountInString(w.Gist); n > domain.GistMax {
		row.refuse(false, "gist_too_long", map[string]string{"id": row.ID, "runes": strconv.Itoa(n)},
			"with origin: before its ids the gist has %d characters, the cap is %d: shorten it here (cerne note gist %s \"...\")", n, domain.GistMax, row.ID)
	}
	for _, q := range w.Questions {
		if n := utf8.RuneCountInString(q); n > domain.GistMax {
			row.refuse(false, "question_too_long", map[string]string{"id": row.ID, "runes": strconv.Itoa(n)},
				"with origin: before its ids a question has %d characters, the cap is %d: shorten it here (cerne note questions %s \"...\")", n, domain.GistMax, row.ID)
			return
		}
	}
}
