package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	// subjectCards is the fewest delivered cards a project needs for a word to
	// be told rare from common.
	subjectCards = 20
	// subjectShare is the most other delivered cards, one in this many, that may
	// have a word of a subject.
	subjectShare = 20
)

// sharedSubject says whether a note has a subject in common with what is at
// hand: a word of its title or gist that the cards, or here, the prompt, hold
// and few other delivered cards have. The card text is split once and the index
// asked once. It is nil, every note having one, with no card, a card or an
// index that cannot be read or too few delivered cards (N-0021).
func sharedSubject(repoDir string, notes []store.Note, cards []string, here string) func(store.Note) bool {
	if len(cards) == 0 {
		return nil
	}
	texts := []string{here}
	for _, c := range cards {
		text, err := subjectText(repoDir, c)
		if err != nil {
			return nil
		}
		texts = append(texts, text)
	}
	hand := wordsOf(strings.Join(texts, "\n"))
	mine := map[string][]string{} // note -> its words at hand
	var asked []string
	for _, n := range notes {
		for _, w := range wordsOf(n.Title + "\n" + n.Gist) {
			if _, ok := slices.BinarySearch(hand, w); ok {
				mine[n.ID] = append(mine[n.ID], w)
				asked = append(asked, w)
			}
		}
	}
	dbPath := filepath.Join(filepath.Dir(repoDir), "index.db")
	total, others, in, ok := index.WordSpread(dbPath, slices.Compact(slices.Sorted(slices.Values(asked))), cards)
	if !ok || total < subjectCards {
		return nil
	}
	return func(n store.Note) bool {
		return slices.ContainsFunc(mine[n.ID], func(w string) bool { return in[w]*subjectShare <= others })
	}
}
