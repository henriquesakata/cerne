package app

import (
	"slices"
	"unicode"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/store"
)

// Swap is one word of a search the glossary swapped (F-0603): From as the
// query had it, To the term of the glossary note Note that forbids it.
type Swap struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note"`
}

// queryWord is one word of a text, folded (case and accents) to be compared,
// with its byte span in the text.
type queryWord struct {
	fold       string
	start, end int
}

// foldedWords splits s into its words: runs of letters and digits.
func foldedWords(s string) []queryWord {
	var out []queryWord
	start := -1
	for i, r := range s + " " {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out = append(out, queryWord{slug.Fold(s[start:i]), start, i})
			start = -1
		}
	}
	return out
}

// findWords is where phrase starts in words, its words in a row; -1 when it
// is not there.
func findWords(words, phrase []queryWord) int {
	for i := 0; len(phrase) > 0 && i+len(phrase) <= len(words); i++ {
		if slices.EqualFunc(words[i:i+len(phrase)], phrase, func(a, b queryWord) bool { return a.fold == b.fold }) {
			return i
		}
	}
	return -1
}

// ExpandWithGlossary is query with each word an active glossary note forbids
// replaced by that note's term, and the swaps; "" and nil when none. One
// direction only: a query that has the term already is left alone for that
// note, and the term never swaps for a forbidden word. A query in FTS5 syntax
// is searched as written.
func ExpandWithGlossary(repoDir, query string) (string, []Swap) {
	if index.UsesFTSSyntax(query) {
		return "", nil
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return "", nil
	}
	typed, out := foldedWords(query), query
	var swaps []Swap
	for _, n := range notes {
		if n.State != domain.NoteActive || !slices.Contains(n.Components, domain.GlossaryComponent) || findWords(typed, foldedWords(n.Title)) >= 0 {
			continue
		}
		for _, f := range n.Forbid {
			words, phrase := foldedWords(out), foldedWords(f)
			if i := findWords(words, phrase); i >= 0 {
				a, b := words[i].start, words[i+len(phrase)-1].end
				swaps = append(swaps, Swap{out[a:b], n.Title, n.ID})
				out = out[:a] + n.Title + out[b:]
				break
			}
		}
	}
	if swaps == nil {
		return "", nil
	}
	return out, swaps
}

// SearchWithGlossary is the search of cerne search, the MCP search tool and
// the Search screen (F-0603): the query as typed and, when the glossary swaps
// a word, the swapped query too, joined without repeating an id (an id and a
// document with perDoc), the lines with every term first, at most limit.
// broadened is whether a line has only some of the terms.
func SearchWithGlossary(repoDir, dbPath, query string, limit int, perDoc bool) ([]index.EntityResult, bool, []Swap, error) {
	search := func(q string) ([]index.EntityResult, bool, error) {
		if !perDoc {
			return index.SearchEntities(dbPath, q, limit)
		}
		docs, broadened, err := index.SearchBroad(dbPath, q, limit)
		out := make([]index.EntityResult, len(docs))
		for i, d := range docs {
			out[i] = index.EntityResult{Result: d, Partial: broadened}
		}
		return out, broadened, err
	}
	res, broadened, err := search(query)
	if err != nil {
		return nil, false, nil, err
	}
	alt, swaps := ExpandWithGlossary(repoDir, query)
	if alt == "" {
		return res, broadened, nil, nil
	}
	more, _, err := search(alt)
	if err != nil {
		return nil, false, nil, err
	}
	all := append(res, more...)
	slices.SortStableFunc(all, func(a, b index.EntityResult) int {
		switch {
		case a.Partial == b.Partial:
			return 0
		case b.Partial:
			return -1
		}
		return 1
	})
	seen := map[string]bool{}
	out := []index.EntityResult{}
	for _, r := range all {
		k := r.EntityID
		if perDoc {
			k += "/" + r.Doc
		}
		if !seen[k] && len(out) < limit {
			seen[k] = true
			out = append(out, r)
		}
	}
	return out, slices.ContainsFunc(out, func(r index.EntityResult) bool { return r.Partial }), swaps, nil
}
