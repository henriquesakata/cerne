package app

import (
	"math"
	"slices"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// What the score says of one note, and how it did on the delivered cards
// (F-0819).

// NoteScore is the part of a note's score that no card changes.
type NoteScore struct {
	Average float64 `json:"average"`
	Ratings int     `json:"ratings"` // the answers that formed the average
	Rule    bool    `json:"rule,omitempty"`
	Uncited bool    `json:"uncited,omitempty"`
}

// NoiseTiming is the noise of a note since its last change, by whether it came
// at the note's moment or before it (F-0825).
type NoiseTiming struct {
	AtMoment int `json:"at_moment"`
	Before   int `json:"before_moment"`
}

// NoteStanding is a note's score, nil when the answers cannot be read, and the
// cards that make row 6 of the table hold it at its file or command: none when
// it does not, and none for a rule. Noise is nil for a note with no moment or
// no noise.
type NoteStanding struct {
	Score      *NoteScore
	RejectedBy []string
	Noise      *NoiseTiming
}

// NoteStandingOf is the standing of note n.
func NoteStandingOf(repoDir string, n store.Note) NoteStanding {
	all, err := noteRatings(repoDir, false)
	if err != nil {
		return NoteStanding{}
	}
	r := all[n.ID]
	average, ratings := r.average()
	s := NoteStanding{Score: &NoteScore{math.Round(average*100) / 100, ratings, isRule(n), r.uncited()}}
	if n.State == domain.NoteActive && !holdsAlways(n) && !isRule(n) && !isTerm(n) && r.rejected() {
		s.RejectedBy = r.timed()
	}
	s.Noise = noiseTiming(repoDir, n)
	return s
}

// noiseTiming counts the noise of n since its last change by when it came; nil
// for a note with no moment, no noise or unreadable answers. It counts again:
// the kept ratings leave out a note only one card called noise.
func noiseTiming(repoDir string, n store.Note) *NoiseTiming {
	if !holdsAtMoment(n) {
		return nil
	}
	all, err := countRatings(repoDir, 1)
	if r := all[n.ID]; err == nil && len(r.Noise) > 0 {
		return &NoiseTiming{len(r.timed()), len(r.Early)}
	}
	return nil
}

// ScoreBand is what the notes the score decided did, by how high it was.
type ScoreBand struct {
	Band       string `json:"band"`
	Notes      int    `json:"notes"`
	Helped     int    `json:"helped"`
	Noise      int    `json:"noise"`
	HeldOpened int    `json:"held_opened"` // held, and its card read it
}

// ScoreBands are the bands over the cards whose record has table rows.
type ScoreBands struct {
	Cards int         `json:"cards_measured"`
	Bands []ScoreBand `json:"bands"`
}

// scoreBands counts the notes of rows 8 and 9 of cards, once per card; nil when
// no record has a row, an older cerne's having none: not measured, never zero.
func scoreBands(cards []KnowledgeCard) *ScoreBands {
	out := ScoreBands{Bands: []ScoreBand{{Band: "up to 3.5"}, {Band: "up to 4.0"}, {Band: "up to 4.5"}, {Band: "above 4.5"}}}
	for _, c := range cards {
		u := c.Record
		if u == nil || len(u.Held) == 0 && !slices.ContainsFunc(u.Shown, func(n CardNote) bool { return n.Line > 0 }) {
			continue
		}
		out.Cards++
		var said NoteAnswer
		if c.Outcome.NoteFeedback != nil {
			said = *c.Outcome.NoteFeedback
		}
		add := func(b int, id string) {
			out.Bands[b].Notes++
			switch {
			case slices.Contains(said.Helped, id):
				out.Bands[b].Helped++
			case slices.Contains(said.Noise, id):
				out.Bands[b].Noise++
			}
		}
		for _, n := range u.Shown {
			// The row says the side of 3.5: a written score may round to it.
			switch {
			case n.Line != 9 || n.Score == 0:
			case n.Score <= 4:
				add(1, n.ID)
			case n.Score <= 4.5:
				add(2, n.ID)
			default:
				add(3, n.ID)
			}
		}
		for _, h := range u.Held {
			add(0, h.ID)
			if h.Opened {
				out.Bands[0].HeldOpened++
			}
		}
	}
	if out.Cards == 0 {
		return nil
	}
	return &out
}

// NoisyRule is a rule two cards or more called noise at its moment and none was
// helped by; Noise names those cards.
type NoisyRule struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	When   []string `json:"when"`
	Noise  []string `json:"noise"`
	Change string   `json:"change"` // the command that changes its conditions
}

// noisyRules are the active ones, by id; nil when the answers or the notes
// cannot be read.
func noisyRules(repoDir string) []NoisyRule {
	ratings, err := noteRatings(repoDir, false)
	if err != nil {
		return nil
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil
	}
	out := []NoisyRule{}
	for _, n := range notes {
		if r := ratings[n.ID]; n.State == domain.NoteActive && isRule(n) && r.rejected() {
			out = append(out, NoisyRule{n.ID, n.Title, append([]string{}, n.When...), r.timed(), "cerne note when " + n.ID + " <trigger>..."})
		}
	}
	return out
}
