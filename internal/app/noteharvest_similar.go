package app

import (
	"regexp"
	"strings"

	"github.com/henriquesakata/cerne/internal/store"
)

// stopwords: short en and pt-BR function words and generic verbs that say
// nothing about a subject (F-0576 crit. 7).
var stopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`the and for are but not you all can was one our out with that this from have has had then when into
		before after first only also must should will would which while where what who how why its their there
		run use using make set get see per via
		que com uma uns umas para por mais como mas nos nas dos das seu sua seus suas ele ela eles elas isso esta este estes estas
		antes depois quando onde ser tem ter foi sao são pela pelo pelas pelos entre sobre sem sob ate até`) {
		m[w] = true
	}
	return m
}()

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// stem is a light stemmer, enough for migration/migrations and
// restart/restarting/restarted: it strips one of ing, ed, es, s.
func stem(w string) string {
	for _, suf := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(suf)+2 && strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

// significantWords are the stems of the words of text that carry a subject.
func significantWords(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range nonWord.Split(strings.ToLower(text), -1) {
		if len([]rune(w)) >= 3 && !stopwords[w] {
			out[stem(w)] = true
		}
	}
	return out
}

// contentSimilar: the note's title has three or more significant words and every
// one of them is in text.
func contentSimilar(noteTitle, text string) bool {
	want := significantWords(noteTitle)
	if len(want) < 3 {
		return false
	}
	have := significantWords(text)
	for w := range want {
		if !have[w] {
			return false
		}
	}
	return true
}

// similarToItem are the live notes a memory item looks like: by title (the
// duplicate guard of note new) or by content (contentSimilar over the item's
// title and body), but except, the note the item itself became. The listing and
// the take share it, so what the list shows is what the take refuses.
func similarToItem(notes []store.Note, title, body, except string) []store.Note {
	out := similarNotes(notes, title, except)
	seen := map[string]bool{}
	for _, n := range out {
		seen[n.ID] = true
	}
	for _, n := range notes {
		if n.ID != except && !seen[n.ID] && n.State == "active" && contentSimilar(n.Title, title+"\n"+body) {
			out = append(out, n)
		}
	}
	return out
}
