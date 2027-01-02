package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// The about: a "trigger" proposal may give (F-0820).

// splitAbout takes the about: conditions out of raw: the others, and the words.
func splitAbout(raw []string) (rest, words []string) {
	for _, t := range raw {
		if domain.AboutWords([]string{strings.TrimSpace(t)}) == nil {
			rest = append(rest, t)
			continue
		}
		words = append(words, domain.AboutWords([]string{strings.TrimSpace(t)})...)
	}
	return rest, words
}

// proposedWhen is the conditions a proposal of raw leaves note n with, whose
// components will be comps. The about: n has stays, whatever raw says, unless a
// card missed the note: then raw swaps it, or takes it out by not repeating it.
// A new about: that the rules refuse leaves alone. The list is empty, never
// nil, when it clears them: nil says "stays". The reason is "" when it holds.
func (c dreamNotesCheck) proposedWhen(n store.Note, comps, raw []string) ([]string, string) {
	rest, words := splitAbout(raw)
	norm, err := domain.NormalizeNoteTriggers(rest)
	if err != nil || len(norm) == 0 && len(rest) > 0 { // only [] clears
		return nil, DreamDropTrigger
	}
	if len(rest) == 0 && len(raw) > 0 { // an about: alone moves no condition
		norm = domain.WithoutAbout(n.When)
	}
	to := append([]string{}, domain.WithoutAbout(norm)...)
	had := domain.AboutWords(n.When)
	miss := c.misses[n.ID]
	swaps := had == nil || len(miss.Missed)+len(miss.Relearned) > 0
	about := had
	if swaps {
		about = nil
		if words != nil {
			about = c.subject(n, to, comps, words)
		}
		// always and subject take no about:, not even the one n had: only it
		// leaves, and the condition goes on.
		if holdsAlone(to) {
			about = nil
		}
	}
	if about == nil {
		return to, ""
	}
	if had != nil && holdsAlone(to) {
		return nil, DreamDropAbout
	}
	return append(to, domain.AboutTrigger(about)), ""
}

// holdsAlone reports always or subject, which take no about: beside them.
func holdsAlone(when []string) bool {
	return slices.Contains(when, domain.TriggerAlways) || slices.Contains(when, domain.TriggerSubject)
}

// subject is the words note n takes as its about: in a proposal of conditions
// when and components comps, in one order, so that a refused proposal does not
// come back with them swapped. When the rules an agent has for an about: refuse
// them, it is the words n has, and the refusal is told.
func (c dreamNotesCheck) subject(n store.Note, when, comps, words []string) []string {
	had := domain.AboutWords(n.When)
	refuse := func(why string) []string {
		*c.refused = append(*c.refused, fmt.Sprintf("%s: about:%s left out — %s", n.ID, ClipExcerpt(oneLine(strings.Join(words, ","))), why))
		return had
	}
	norm, err := domain.NormalizeNoteTriggers([]string{domain.AboutTrigger(words)})
	if err != nil {
		return refuse(err.Error()) // it quotes the word
	}
	sorted := slices.Sorted(slices.Values(domain.AboutWords(norm)))
	if sameItems(sorted, had) && !holdsAlone(when) {
		return had
	}
	after := n
	after.When, after.Components = slices.Concat(n.When, when), slices.Concat(n.Components, comps)
	if why := keptFromSubject(after, sorted, c.cards[n.ID].HelpedCards, c.reads.subject); why != "" {
		return refuse(fmt.Sprintf("%q: the note %s", strings.Join(sorted, ","), why))
	}
	texts, err := c.reads.delivered()
	if err == nil {
		err = commonSubject(texts, sorted)
	}
	if err != nil {
		return refuse(strings.ReplaceAll(err.Error(), "\n", "; ")) // one line per note
	}
	return sorted
}

// takesSubject reports whether the about: p gains takes note p.Target away from
// a card it helped since.
func takesSubject(repoDir string, p store.DreamProposal, helped []string) bool {
	if p.NewWhen == nil {
		return false
	}
	words := domain.AboutWords(*p.NewWhen)
	if words == nil || sameItems(words, domain.AboutWords(p.WhenBefore)) {
		return false
	}
	n, err := store.LoadNote(repoDir, p.Target)
	if err != nil {
		return false // moveNote refuses it
	}
	n.When = *p.NewWhen
	if p.NewComponents != nil {
		n.Components = *p.NewComponents
	}
	return keptFromSubject(n, words, helped, plainSubject(repoDir)) != ""
}
