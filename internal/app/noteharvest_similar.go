package app

import (
	"regexp"
	"sort"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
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
	for w := range wordCounts(text) {
		out[w] = true
	}
	return out
}

// wordCounts is significantWords with the occurrences counted (F-0647: the
// term frequency of a card's text weighs in the ranking of related items).
func wordCounts(text string) map[string]int {
	out := map[string]int{}
	for _, w := range nonWord.Split(strings.ToLower(text), -1) {
		if len([]rune(w)) >= 3 && !stopwords[w] {
			out[stem(w)]++
		}
	}
	return out
}

// contentOverlap counts the significant words of noteTitle found in text. The
// rule is the ratio, not the words: half or more of them, and at least two.
func contentOverlap(noteTitle, text string) (found, total int) {
	want, have := significantWords(noteTitle), significantWords(text)
	for w := range want {
		if have[w] {
			found++
		}
	}
	return found, len(want)
}

// maxSimilar is how many notes the listing shows to compare.
const maxSimilar = 3

// similarToItem are the live notes whose subject a memory item shares: by title
// (the duplicate guard of note new) or by content (contentOverlap over the
// item's title and body), but except, the note the item itself became. The
// best overlap comes first, at most maxSimilar, each with its summary. The
// listing and the take share it, so what the list shows is what the take refuses.
func similarToItem(repoDir string, notes []store.Note, title, body, except string) []SimilarMatch {
	type scored struct {
		n     store.Note
		score float64
		found int
	}
	var hits []scored
	byTitle := map[string]bool{}
	for _, n := range similarNotes(notes, title, []string{except}) {
		byTitle[n.ID] = true
		hits = append(hits, scored{n, 2, 99}) // the title guard outranks any overlap
	}
	for _, n := range notes {
		if n.ID == except || byTitle[n.ID] || n.State != "active" {
			continue
		}
		if f, tot := contentOverlap(n.Title, title+"\n"+body); f >= 2 && f*2 >= tot {
			hits = append(hits, scored{n, float64(f) / float64(tot), f})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].found > hits[j].found
	})
	if len(hits) > maxSimilar {
		hits = hits[:maxSimilar]
	}
	var out []SimilarMatch
	for _, h := range hits {
		out = append(out, SimilarMatch{ID: h.n.ID, State: string(h.n.State), Title: h.n.Title, Gist: noteSummary(repoDir, h.n)})
	}
	return out
}

// noteSummary is the note's gist, else the first line of its body.
func noteSummary(repoDir string, n store.Note) string {
	if n.Gist != "" {
		return n.Gist
	}
	doc, err := store.LoadNoteContent(repoDir, n.ID)
	if err != nil {
		return ""
	}
	if rest, ok := strings.CutPrefix(doc, "---\n"); ok {
		if _, after, ok := strings.Cut(rest, "\n---\n"); ok {
			doc = after
		}
	}
	for _, l := range strings.Split(doc, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "<!--") {
			continue
		}
		if r := []rune(l); len(r) > 160 {
			l = string(r[:160]) + "..."
		}
		return l
	}
	return ""
}

// maxClosest is how many search hits a proposed item shows; maxQueryWords caps
// the query (the search itself reads at most eight terms).
const (
	maxClosest    = 2
	maxQueryWords = 8
)

// queryWords is the search query of an item: its significant words (the
// longest are the most telling), at most maxQueryWords, in text order.
func queryWords(text string) string {
	var words []string
	seen := map[string]bool{}
	for _, w := range nonWord.Split(strings.ToLower(text), -1) {
		if len([]rune(w)) >= 3 && !stopwords[w] && !seen[w] {
			seen[w] = true
			words = append(words, w)
		}
	}
	if len(words) > maxQueryWords {
		keep := map[string]bool{}
		byLen := append([]string(nil), words...)
		sort.SliceStable(byLen, func(i, j int) bool { return len(byLen[i]) > len(byLen[j]) })
		for _, w := range byLen[:maxQueryWords] {
			keep[w] = true
		}
		var kept []string
		for _, w := range words {
			if keep[w] {
				kept = append(kept, w)
			}
		}
		words = kept
	}
	return strings.Join(words, " ")
}

// closestNotes are the active notes the cerne search (index.SearchEntities, the
// engine of `cerne search`) finds for an item's title and body, best first, at
// most maxClosest. No threshold: the search's own rank decides, and nothing is
// listed when it finds nothing. A failing index lists nothing.
func closestNotes(dbPath string, notes map[string]store.Note, repoDir, title, body string) []SimilarMatch {
	q := queryWords(title + "\n" + body)
	if q == "" {
		return nil
	}
	hits, _, err := index.SearchEntities(dbPath, q, 20)
	if err != nil {
		return nil
	}
	var out []SimilarMatch
	for _, h := range hits {
		n, ok := notes[h.EntityID]
		if !ok || h.Kind != "note" || n.State != domain.NoteActive {
			continue
		}
		out = append(out, SimilarMatch{ID: n.ID, State: string(n.State), Title: n.Title, Gist: noteSummary(repoDir, n)})
		if len(out) == maxClosest {
			break
		}
	}
	return out
}
