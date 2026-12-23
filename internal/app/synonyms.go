package app

import (
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// SynonymPair is a word a search found nothing with and the word the same
// session found and read with right after (F-0603): Missed is the words only
// the search with no result had, Found those only the one that found had, as
// typed the last time, with the id the session read then.
type SynonymPair struct {
	Missed string    `json:"missed"`
	Found  string    `json:"found"`
	Count  int       `json:"count"`
	Last   time.Time `json:"last"`
	Read   string    `json:"read"`
	// Command is the note command that makes the search find it: forbid on
	// the glossary note of the term, or a new glossary note (with --force
	// when note new's duplicate guard would refuse it); "" when Missed is
	// shorter than domain.MinForbidLen.
	Command string `json:"command"`
	// Queries is the searches with no result it came from, as the no-result
	// list shows them: the screen drops their gap advice for this one.
	Queries []string `json:"queries"`

	keys []string // the normalized searches with no result, to fill Queries
}

// pairCommand is the command of p (see SynonymPair.Command): the glossary
// note is the one the session read, else the active one whose term is p.Found.
func pairCommand(p SynonymPair, notes []store.Note) string {
	if utf8.RuneCountInString(p.Missed) < domain.MinForbidLen {
		return ""
	}
	found := foldedWords(p.Found)
	var term *store.Note
	for i, n := range notes {
		if !isGlossary(n) {
			continue
		}
		if n.ID == p.Read {
			term = &notes[i]
			break
		}
		if t := foldedWords(n.Title); term == nil && len(t) == len(found) && findWords(found, t) == 0 {
			term = &notes[i]
		}
	}
	if term == nil {
		cmd := `cerne note new ` + QuoteArg(p.Found) + ` --component glossary --gist '<…>' --forbid ` + QuoteArg(p.Missed)
		// The term is often the start of the note's title, so note new's
		// duplicate guard (similarNotes) would refuse the command as shown.
		if len(similarNotes(notes, p.Found, nil)) > 0 {
			cmd += " --force"
		}
		return cmd
	}
	args := []string{"cerne note forbid", term.ID}
	for _, w := range append(slices.Clone(term.Forbid), p.Missed) {
		if strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			w = QuoteArg(w)
		}
		args = append(args, w)
	}
	return strings.Join(args, " ")
}

// quoteArg is s in single quotes for the shell, where nothing expands (! $ `
// stay inert in bash and zsh); a quote inside closes, escapes and reopens.
// QuoteArg is s as one single-quoted shell argument, for a command cerne prints.
func QuoteArg(s string) string { return `'` + strings.ReplaceAll(s, `'`, `'\''`) + `'` }

// synonymPairs is the pairs from since on, the most repeated first, then the
// most recent, at most topQueries; never nil. A search with no result pairs
// with the first search of its session with a result, within readWindow,
// that the session read (followed); only search counts, as for the unread.
func synonymPairs(cacheDir string, notes []store.Note, since time.Time, noResult []QueryCount) []SynonymPair {
	reads := map[string][]readRecord{}
	for _, r := range readReads(cacheDir) {
		reads[r.Session] = append(reads[r.Session], r)
	}
	sessions := map[string][]QueryRecord{}
	for _, q := range readQueries(cacheDir) {
		if q.Command == "search" && q.Session != "" {
			sessions[q.Session] = append(sessions[q.Session], q)
		}
	}
	pairs := map[string]*SynonymPair{}
	for sess, qs := range sessions {
		sort.SliceStable(qs, func(i, j int) bool { return qs[i].TS.Before(qs[j].TS) })
		for i, miss := range qs {
			if miss.Results != 0 || miss.TS.Before(since) {
				continue
			}
			for _, hit := range qs[i+1:] {
				if hit.TS.Sub(miss.TS) > readWindow {
					break
				}
				id := readOf(hit, reads[sess])
				if hit.Results == 0 || id == "" {
					continue
				}
				missed, found := onlyIn(miss.Query, hit.Query), onlyIn(hit.Query, miss.Query)
				if missed != "" && found != "" {
					countPair(pairs, missed, found, id, normalizeQuery(miss.Query), hit.TS)
				}
				break
			}
		}
	}
	out := make([]SynonymPair, 0, len(pairs))
	for _, p := range pairs {
		if swapCovers(notes, p.Missed) {
			continue // registered already: the search swaps the word
		}
		p.Command = pairCommand(*p, notes)
		p.Queries = []string{}
		for _, c := range noResult {
			if slices.Contains(p.keys, normalizeQuery(c.Query)) {
				p.Queries = append(p.Queries, c.Query)
			}
		}
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return a.Missed < b.Missed
	})
	if len(out) > topQueries {
		out = out[:topQueries]
	}
	return out
}

// swapCovers is whether an active glossary note forbids words of text, so the
// search swaps them already.
func swapCovers(notes []store.Note, text string) bool {
	words := foldedWords(text)
	for _, n := range notes {
		if isGlossary(n) && slices.ContainsFunc(n.Forbid, func(f string) bool { return findWords(words, foldedWords(f)) >= 0 }) {
			return true
		}
	}
	return false
}

// onlyIn is the words of a that b does not have, accents and case folded to
// compare, lower case as typed, in a's order.
func onlyIn(a, b string) string {
	var have []string
	for _, w := range foldedWords(b) {
		have = append(have, w.fold)
	}
	var out []string
	for _, w := range foldedWords(a) {
		if !slices.Contains(have, w.fold) {
			out = append(out, strings.ToLower(a[w.start:w.end]))
		}
	}
	return strings.Join(out, " ")
}

// countPair counts one pair, at ts, on its line of m: the newest names it.
func countPair(m map[string]*SynonymPair, missed, found, read, missKey string, ts time.Time) {
	key := normalizeQuery(missed) + "\x00" + normalizeQuery(found)
	p := m[key]
	if p == nil {
		p = &SynonymPair{}
		m[key] = p
	}
	p.Count++
	if !slices.Contains(p.keys, missKey) {
		p.keys = append(p.keys, missKey)
	}
	if !ts.Before(p.Last) {
		p.Missed, p.Found, p.Read, p.Last = missed, found, read, ts
	}
}
