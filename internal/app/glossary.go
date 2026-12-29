package app

import (
	"maps"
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

// isGlossary is whether n is an active glossary note (F-0550).
func isGlossary(n store.Note) bool {
	return n.State == domain.NoteActive && slices.Contains(n.Components, domain.GlossaryComponent)
}

// ExpandWithGlossary is query with each word an active glossary note forbids
// replaced by that note's term, and the swaps, in note order; "" and nil when
// none. One direction only: a query that has the term already is left alone
// for that note, and the term never swaps for a forbidden word. Every note
// matches the words as typed, so a term put in is never swapped again; on a
// word two notes forbid, the lowest id wins (LoadAllNotes is in id order). A
// query in FTS5 syntax is searched as written.
func ExpandWithGlossary(repoDir, query string) (string, []Swap) {
	if index.UsesFTSSyntax(query) {
		return "", nil
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return "", nil
	}
	type span struct {
		a, b int
		n    store.Note
	}
	typed := foldedWords(query)
	var spans []span
	for _, n := range notes {
		if !isGlossary(n) || findWords(typed, foldedWords(n.Title)) >= 0 {
			continue
		}
		for _, f := range n.Forbid {
			phrase := foldedWords(f)
			i := findWords(typed, phrase)
			if i < 0 {
				continue
			}
			a, b := typed[i].start, typed[i+len(phrase)-1].end
			if !slices.ContainsFunc(spans, func(s span) bool { return a < s.b && s.a < b }) {
				spans = append(spans, span{a, b, n})
				break
			}
		}
	}
	if spans == nil {
		return "", nil
	}
	swaps := make([]Swap, len(spans))
	for i, s := range spans {
		swaps[i] = Swap{query[s.a:s.b], s.n.Title, s.n.ID}
	}
	// Rewrite from the end, so each span's offsets still hold.
	slices.SortFunc(spans, func(x, y span) int { return y.a - x.a })
	out := query
	for _, s := range spans {
		out = out[:s.a] + s.n.Title + out[s.b:]
	}
	return out, swaps
}

// SearchAnswer is what a search answers, to the CLI, the MCP search tool and
// the Search screen. Current is the group of knowledge in force that opens it
// (F-0720), never nil.
type SearchAnswer struct {
	Results   []index.EntityResult
	Current   []index.EntityResult
	Weak      bool // no entry of Current covers most of the query: Results come first (F-0750)
	Broadened bool // a line has only some of the terms
	Swaps     []Swap
	Abandoned []index.EntityResult // matched and left out, by SearchLive only (F-0746)
}

// openingLines is how many entries in force open an answer; the lines after
// them are the best results of any kind (F-0756).
const openingLines = 3

// Shown is an answer in the three parts it is read in, no entity twice: the
// entries in force that open it (none when the group is weak), the list, and
// the rest of the group. The list has at most limit results from outside the
// group, all of them when limit is negative; an entry of the group ranked
// among them keeps its place and does not count.
func (a SearchAnswer) Shown(limit int) (opening, list, rest []index.EntityResult) {
	has := func(rs []index.EntityResult, r index.EntityResult) bool {
		return slices.ContainsFunc(rs, func(o index.EntityResult) bool { return o.EntityID == r.EntityID })
	}
	group := a.Current
	if a.Weak {
		group = nil // the list comes first, so each of its lines counts
	} else {
		opening = a.Current[:min(len(a.Current), openingLines)]
	}
	n := 0
	for _, r := range a.Results {
		if n == limit {
			break
		}
		if has(opening, r) {
			continue
		}
		list = append(list, r)
		if !has(group, r) {
			n++
		}
	}
	for _, r := range a.Current {
		if !has(opening, r) && !has(list, r) {
			rest = append(rest, r)
		}
	}
	return opening, list, rest
}

// SummaryLines is the list of cerne search's default answer, the limit it
// gives Shown.
const SummaryLines = 5

// currentLimit caps the group in force; --limit sizes the list only.
const currentLimit = 5

// exactFirst puts the lines with every term of their query before the partial
// ones, so the partial lines of the query as typed never cut an exact line of
// the swapped one.
func exactFirst(rs []index.EntityResult) {
	slices.SortStableFunc(rs, func(a, b index.EntityResult) int {
		switch {
		case a.Partial == b.Partial:
			return 0
		case b.Partial:
			return -1
		}
		return 1
	})
}

// SearchWithGlossary is the search of cerne search, the MCP search tool and
// the Search screen (F-0603): the query as typed and, when the glossary swaps
// a word, the swapped query too, joined without repeating an id (an id and a
// document with perDoc), the lines with every term first, at most limit. The
// group in force is fed by both queries; --per-doc has none.
func SearchWithGlossary(repoDir, dbPath, query string, limit int, perDoc bool) (SearchAnswer, error) {
	return searchWithGlossary(repoDir, dbPath, query, limit, perDoc, true)
}

// SearchLive is SearchWithGlossary without what the project abandoned, which
// comes apart in Abandoned (F-0746).
func SearchLive(repoDir, dbPath, query string, limit int, perDoc bool) (SearchAnswer, error) {
	return searchWithGlossary(repoDir, dbPath, query, limit, perDoc, false)
}

func searchWithGlossary(repoDir, dbPath, query string, limit int, perDoc, history bool) (SearchAnswer, error) {
	var gone []index.EntityResult
	search := func(q string) ([]index.EntityResult, bool, error) {
		broad := index.SearchBroad
		if history && !perDoc {
			return index.SearchEntities(dbPath, q, limit)
		}
		if !history {
			live, out, broadened, err := index.SearchLive(dbPath, q, limit)
			// The list by documents has partial lines only when none has every term.
			exactOnly := perDoc && slices.ContainsFunc(slices.Concat(live, out), func(r index.EntityResult) bool { return !r.Partial })
			for _, r := range out {
				if !(exactOnly && r.Partial) && !slices.ContainsFunc(gone, func(g index.EntityResult) bool { return g.EntityID == r.EntityID }) {
					gone = append(gone, r)
				}
			}
			if !perDoc || err != nil {
				return live, broadened, err
			}
			broad = index.SearchBroadLive
		}
		docs, broadened, err := broad(dbPath, q, limit)
		out := make([]index.EntityResult, len(docs))
		for i, d := range docs {
			out[i] = index.EntityResult{Result: d, Partial: broadened}
		}
		return out, broadened, err
	}
	alt, swaps := ExpandWithGlossary(repoDir, query)
	// The group is a query of its own, so it runs beside the list's: one after
	// the other added over 100 ms to the slowest searches (F-0720).
	current, currentErr := []index.EntityResult{}, error(nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if !perDoc {
			current, currentErr = currentGroup(dbPath, query, alt, currentLimit)
		}
	}()
	answer, err := listAndSwaps(search, query, alt, swaps, limit, perDoc)
	<-done
	if err != nil {
		return SearchAnswer{}, err
	}
	if currentErr != nil {
		return SearchAnswer{}, currentErr
	}
	answer.Current, answer.Abandoned = current, gone
	answer.Weak = len(current) > 0 && !index.CoversQuery(current)
	return answer, nil
}

// Replacement is an entity that took the place of an abandoned one.
type Replacement struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Replacements are the entities in force that replaced the abandoned ones, at
// the end of each chain, without repeating one or naming those in shown.
func Replacements(repoDir string, abandoned []index.EntityResult, shown map[string]bool) []Replacement {
	out := []Replacement{}
	seen := maps.Clone(shown)
	for _, r := range abandoned {
		id, ok, err := TerminalSuccessor(repoDir, r.EntityID)
		if err != nil || !ok || seen[id] {
			continue
		}
		seen[id] = true
		if m, _, err := store.LoadMeta(repoDir, id); err == nil && !domain.Abandoned(m.State) {
			out = append(out, Replacement{id, m.Title})
		}
	}
	return out
}

// currentGroup is the group in force of query and, when the glossary swapped a
// word, of alt, at most limit entries (all of them when limit is negative).
func currentGroup(dbPath, query, alt string, limit int) ([]index.EntityResult, error) {
	var groups []index.EntityResult
	for _, q := range []string{query, alt} {
		if q == "" {
			continue
		}
		group, err := index.SearchCurrent(dbPath, q, limit)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group...)
	}
	if alt != "" {
		exactFirst(groups)
		index.ReferencesLast(groups)
	}
	current, seen := []index.EntityResult{}, map[string]bool{}
	for _, r := range groups {
		if !seen[r.EntityID] && len(current) != limit {
			seen[r.EntityID] = true
			current = append(current, r)
		}
	}
	return current, nil
}

// listAndSwaps is the list of SearchWithGlossary: the lines of query and, when
// the glossary swapped a word, those of alt.
func listAndSwaps(search func(string) ([]index.EntityResult, bool, error), query, alt string, swaps []Swap, limit int, perDoc bool) (SearchAnswer, error) {
	res, broadened, err := search(query)
	if err != nil {
		return SearchAnswer{}, err
	}
	if alt == "" {
		return SearchAnswer{Results: res, Broadened: broadened}, nil
	}
	more, _, err := search(alt)
	if err != nil {
		return SearchAnswer{}, err
	}
	all := append(res, more...)
	exactFirst(all)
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
	partial := slices.ContainsFunc(out, func(r index.EntityResult) bool { return r.Partial })
	return SearchAnswer{Results: out, Broadened: partial, Swaps: swaps}, nil
}
