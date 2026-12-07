package guide

import (
	"database/sql"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/slug"
)

// maxText is the longest section text a result carries, ellipsis included.
const maxText = 1200

// k1 and b are the bm25 constants of the length factor.
const (
	k1 = 1.2
	b  = 0.75
)

// longSection is how many times the corpus average a section's length must
// pass before the length factor shrinks it: every FAQ entry and command help
// stays under it, so only the long skill and reference sections, which cover
// many words by length alone, shrink (F-0584).
const longSection = 2

// Search ranks sections against query in an in-memory FTS5 index and returns
// the best limit of them, texts cut to maxText. A section scores the rarity
// weight (the bm25 idf) of each question term it holds, each term once, times
// a length factor that only shrinks sections past longSection times the
// average, plus the weight again of each term in its title (F-0584). So a rare
// term outweighs common ones, a long section does not win by covering common
// words, and a short one does not win by being short. Every term that matches
// some section counts, however long the question. Equal scores fall to the
// source (faq, then skill, then help), then to bm25. Nothing matching, or a
// blank query, returns nil.
func Search(sections []Section, query string, limit int) []Section {
	terms := index.Terms(query)
	if len(terms) == 0 {
		terms = fallbackTerms(query)
	}
	if len(terms) == 0 || len(sections) == 0 {
		return nil
	}
	db, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return nil
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // every connection to :memory: is its own database
	if _, err := db.Exec(`CREATE VIRTUAL TABLE s USING fts5(title, text)`); err != nil {
		return nil
	}
	if err := insertAll(db, sections); err != nil {
		return nil
	}
	// Each term's sections, in question order; a term matching nothing drops out.
	var kept []index.Term
	var ids [][]int
	for _, t := range byStem(terms) {
		got, err := rowids(db, `SELECT rowid FROM s WHERE s MATCH ?`, t.Match)
		if err != nil {
			return nil
		}
		if len(got) > 0 {
			kept, ids = append(kept, t), append(ids, got)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	matches := make([]string, len(kept))
	weight := make([]float64, len(kept))
	n := float64(len(sections))
	for i, t := range kept {
		df := float64(len(ids[i]))
		matches[i], weight[i] = t.Match, math.Log(1+(n-df+0.5)/(df+0.5))
	}
	order, err := rowids(db, `SELECT rowid FROM s WHERE s MATCH ? ORDER BY bm25(s, 3.0, 1.0)`, strings.Join(matches, " OR "))
	if err != nil || len(order) == 0 {
		return nil
	}
	held := map[int]float64{}
	for i := range kept { // term order, never map order: the same sum every run
		for _, id := range ids[i] {
			held[id] += weight[i]
		}
	}
	factor := lengthFactors(sections)
	score := map[int]float64{}
	for _, id := range order {
		score[id] = factor[id]*held[id] + titleWeight(sections[id].Title, kept, weight)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if score[a] != score[b] {
			return score[a] > score[b]
		}
		return sourceRank(sections[a].Source) < sourceRank(sections[b].Source) // equal score: bm25 order (stable) decides within a source
	})
	if limit > 0 && len(order) > limit {
		order = keepNamedCommand(sections, order, query, limit)
	}
	out := make([]Section, len(order))
	for i, id := range order {
		out[i] = sections[id]
		out[i].Text = cut(out[i].Text)
	}
	return out
}

// byStem keeps one term per stem, in question order: "card" and "cards" are
// one idea of the question and count once. The form kept is the one whose
// query also matches the stem as a prefix (a word past minStemTerm letters), so
// no section the other form matched is lost.
func byStem(terms []index.Term) []index.Term {
	at := map[string]int{}
	var out []index.Term
	for _, t := range terms {
		i, seen := at[t.Stem]
		if !seen {
			at[t.Stem] = len(out)
			out = append(out, t)
		} else if out[i].Word == out[i].Stem && t.Word != t.Stem {
			out[i] = t
		}
	}
	return out
}

// insertAll loads the sections in one transaction: a statement each, auto-
// committed, cost most of a query's time.
func insertAll(db *sql.DB, sections []Section) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	for i, sec := range sections {
		if _, err := tx.Exec(`INSERT INTO s (rowid, title, text) VALUES (?, ?, ?)`, i, sec.Title, sec.Text); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// lengthFactors is the bm25 length factor of each section, its length counted
// in words of title and text and floored at longSection times the average: a
// long section shrinks, a shorter one keeps factor 1 (N-0105: shortness alone
// must not win).
func lengthFactors(sections []Section) []float64 {
	lens := make([]float64, len(sections))
	var total float64
	for i, s := range sections {
		lens[i] = float64(len(words(s.Title)) + len(words(s.Text)))
		total += lens[i]
	}
	ref := longSection * total / float64(len(sections))
	out := make([]float64, len(sections))
	for i, l := range lens {
		r := 1.0
		if ref > 0 && l > ref {
			r = l / ref
		}
		out[i] = (k1 + 1) / (1 + k1*(1-b+b*r))
	}
	return out
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func rowids(db *sql.DB, q, match string) ([]int, error) {
	rows, err := db.Query(q, match)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// fallbackTerms serves a query whose words are all too short or stopwords
// (e.g. "ui"): every word of two letters or more that is no stopword is a term, quoted so it never reaches MATCH as syntax.
func fallbackTerms(query string) []index.Term {
	var out []index.Term
	for _, w := range strings.FieldsFunc(query, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		f := slug.Fold(w)
		if utf8.RuneCountInString(f) < 2 || index.IsStopword(f) {
			continue
		}
		out = append(out, index.Term{Word: f, Stem: f, Match: `"` + strings.ReplaceAll(w, `"`, `""`) + `"`})
	}
	return out
}

// keepNamedCommand cuts order to limit but, when the query is exactly the name
// of a command ("show" for "cerne show") whose help the cut would drop, gives
// that help the last slot: asking for a command by its name must bring its help
// even when other sections mention the word more (F-0399).
func keepNamedCommand(sections []Section, order []int, query string, limit int) []int {
	if limit < 2 { // the single best hit is never replaced
		return order[:limit]
	}
	top := order[:limit]
	for _, id := range order[limit:] {
		if namesCommand(sections[id], query) {
			for _, t := range top {
				if namesCommand(sections[t], query) {
					return top
				}
			}
			out := append([]int(nil), top...)
			out[limit-1] = id
			return out
		}
	}
	return top
}

// namesCommand reports whether the query is exactly the name of the command a
// help section describes.
func namesCommand(s Section, query string) bool {
	return strings.HasPrefix(s.Source, "help: ") && slug.Fold(strings.TrimSpace(query)) == slug.Fold(strings.TrimPrefix(s.Title, "cerne "))
}

// titleWeight sums the weights of the terms whose word, or stem as a prefix,
// is a word of title.
func titleWeight(title string, terms []index.Term, weight []float64) float64 {
	ws := words(slug.Fold(title))
	var sum float64
	for i, t := range terms {
		for _, w := range ws {
			if w == t.Word || (t.Stem != t.Word && strings.HasPrefix(w, t.Stem)) {
				sum += weight[i]
				break
			}
		}
	}
	return sum
}

// sourceRank orders equal-coverage sections: the FAQ answers a question
// directly, the skill explains the concept, the command help is the reference.
func sourceRank(source string) int {
	switch {
	case source == "faq":
		return 0
	case strings.HasPrefix(source, "skill: "), strings.HasPrefix(source, "reference: "):
		return 1
	}
	return 2
}

// cut shortens text to maxText runes, ending in an ellipsis when it cuts.
func cut(text string) string {
	if utf8.RuneCountInString(text) <= maxText {
		return text
	}
	return string([]rune(text)[:maxText-1]) + "…"
}
