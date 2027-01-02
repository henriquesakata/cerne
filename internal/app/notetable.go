package app

import (
	"slices"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// One table and one score decide whether a note reaches the agent (F-0819), at
// every point that offers notes. The table is read top down, and the first row
// that matches decides:
//
//	1  a check enforces its rule before the push, and no link or term brought it: held
//	2  the card or its epic link it, or the card uses its glossary term: arrives
//	3  it holds in every card: arrives
//	4  it has about:, and nothing at hand deals with it: held
//	5  it is only for its subject and came by component or text: held
//	6  at the file or command that brought it: arrives, unless rejected (by noise at its moment) and no rule
//	7  a rule with no edit: or bash: condition: arrives
//	8  its score is not above scoreBar: held
//	9  else: arrives
//
// It is read once for each way that brought the note. A glossary term is never
// held by rows 6 and 8.

// NoteWay is what brought a note to a binding point.
type NoteWay int

// The ways. The hooks and the prompt reminder name theirs.
const (
	wayLink      NoteWay = iota // a link of the card or its epic, or a glossary term it uses
	wayFile                     // a file the card's spec or plan cites
	wayComponent                // a component of the card
	wayText                     // the text of the card
	ByEdit                      // the file being edited
	ByCommand                   // the command being run
	ByRequest                   // the words of the prompt
	wayBlock                    // the session's project block
)

// The score of a note: the average of what the delivered cards answered, a
// card it helped giving scoreHelped (scoreStar with a star, F-0824) and one it
// was noise to scoreNoise, plus
// four adjustments. Every note starts at scoreStart, which weighs as
// scoreStartWeight answers, and arrives above scoreBar.
const (
	scoreStart       = 3.5
	scoreStartWeight = 2
	scoreHelped      = 5
	scoreStar        = 6
	scoreNoise       = 1
	scoreBar         = 3.5
	scoreStep        = 0.5
	// rejectedAt is how many noise answers the average takes the first of, and
	// how many reject a note at its file or command.
	rejectedAt = 2
	// uncitedAt is how many cards got a note and cited it neither way before
	// that counts against it.
	uncitedAt = 3
)

// noteTable is what one point knows of the notes it offers. The zero value
// holds back only what is only for its subject.
type noteTable struct {
	covered map[string]bool // CoveredNotes
	off     map[string]bool // OffSubject
	ratings map[string]noteRating
	rated   bool                  // false: the answers cannot be read, rows 6 and 8 hold nothing
	shares  func(store.Note) bool // has a word in common; nil: every note does
	all     bool                  // --all: the text brings what is only for its subject
}

// noteRating is what the delivered cards say of one note: how many it helped,
// how many got it since its last change and cited it neither way, and the ones
// that called it noise since then, Early being those before its moment
// (F-0825). The average takes every one of them.
type noteRating struct {
	Helped  int      `json:"helped,omitempty"`
	Starred int      `json:"starred,omitempty"` // of Helped (F-0824)
	Uncited int      `json:"uncited,omitempty"`
	Noise   []string `json:"noise,omitempty"`
	Early   []string `json:"early,omitempty"`
}

// timed are the noise answers that count against the note at its file or
// command: all but the ones before its moment.
func (r noteRating) timed() []string {
	return slices.DeleteFunc(slices.Clone(r.Noise), func(c string) bool { return slices.Contains(r.Early, c) })
}

// rejected reports a note nobody was helped by and rejectedAt cards called noise
// at its moment.
func (r noteRating) rejected() bool { return r.Helped == 0 && len(r.timed()) >= rejectedAt }

// uncited reports a note nobody was helped by and uncitedAt cards got and cited
// neither way.
func (r noteRating) uncited() bool { return r.Helped == 0 && r.Uncited >= uncitedAt }

// average is the average of the answers, and how many formed it.
func (r noteRating) average() (float64, int) {
	noise := len(r.Noise)
	if noise < rejectedAt { // one answer alone takes no note out
		noise = 0
	}
	return (scoreStart*scoreStartWeight + float64(scoreHelped*r.Helped+(scoreStar-scoreHelped)*r.Starred+scoreNoise*noise)) /
		float64(scoreStartWeight+r.Helped+noise), r.Helped + noise
}

// score is the average of the answers plus the adjustments, for a note that
// way brought.
func (r noteRating) score(n store.Note, way NoteWay, shares bool) float64 {
	s, _ := r.average()
	if shares {
		s += scoreStep
	}
	if isRule(n) {
		s += scoreStep
	}
	if way == wayComponent && holdsAtMoment(n) {
		s -= scoreStep
	}
	if r.uncited() {
		s -= scoreStep
	}
	return s
}

// isRule reports a note tagged as a rule of the project.
func isRule(n store.Note) bool { return slices.Contains(n.Components, domain.ConventionComponent) }

// isTerm reports a glossary term.
func isTerm(n store.Note) bool { return slices.Contains(n.Components, domain.GlossaryComponent) }

// noteVerdict is the row that decided, the score of rows 8 and 9, and whether
// the note arrives.
type noteVerdict struct {
	line    int
	score   float64
	arrives bool
}

// row is what a delivery records of the verdict.
func (v noteVerdict) row() NoteRow { return NoteRow{v.line, v.score} }

// barred reports a note the text has no place for, whether or not a check
// covers it: off its subject, only for its subject, or rejected and not one
// that holds in every card.
func (t noteTable) barred(n store.Note) bool {
	return t.off[n.ID] || !t.all && slices.Contains(n.When, domain.TriggerSubject) ||
		t.rated && t.ratings[n.ID].rejected() && !isTerm(n) && !holdsAlways(n)
}

// decide reads the table for note n that way brought, linked saying whether
// row 2 holds.
func (t noteTable) decide(n store.Note, way NoteWay, linked bool) noteVerdict {
	hook := way == ByEdit || way == ByCommand
	switch {
	case t.covered[n.ID] && !linked:
		return noteVerdict{line: 1}
	case linked:
		return noteVerdict{line: 2, arrives: true}
	case holdsAlways(n):
		return noteVerdict{line: 3, arrives: true}
	case t.off[n.ID]:
		return noteVerdict{line: 4}
	case slices.Contains(n.When, domain.TriggerSubject) && (way == wayComponent || way == wayText && !t.all):
		return noteVerdict{line: 5}
	case hook:
		held := t.rated && t.ratings[n.ID].rejected() && !isRule(n) && !isTerm(n)
		return noteVerdict{line: 6, arrives: !held}
	case isRule(n) && !holdsAtMoment(n):
		return noteVerdict{line: 7, arrives: true}
	}
	v := noteVerdict{line: 9, arrives: true}
	if !t.rated || isTerm(n) {
		return v // nothing measured, or nothing the score decides
	}
	v.score = t.ratings[n.ID].score(n, way, t.shares == nil || t.shares(n))
	if v.score <= scoreBar {
		v.line, v.arrives = 8, false
	}
	return v
}
