package index

import (
	"cmp"
	"database/sql"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/slug"
)

// titleWeight is the bm25 weight of the title column against 1 for the body
// and the id (F-0367): the title is the summary the author chose.
const titleWeight = 4.0

// maxCoverageTerms caps the per-term MATCH queries of the coverage ranking.
// ponytail: the OR query reads the record of every matching row (~200 ms for
// 3.3k rows on a large client project's index); a compact rowid->entity side table would
// cut that if search latency starts to matter.
const maxCoverageTerms = 8

// entityRowsSQL ranks matching documents by bm25 over the columns entity_id,
// kind, doc, state, title, body, superseded_by, questions (index.go
// createTableSQL), the questions weighing as the title (F-0742). The first %%s
// is the questions read with each row, the second a filter ("" or an "AND …"
// suffix).
var entityRowsSQL = fmt.Sprintf(`SELECT rowid, entity_id, kind, doc, state, title, superseded_by, %%s
	FROM docs WHERE docs MATCH ?%%s ORDER BY bm25(docs, 1.0, 0, 0, 0, %g, 1.0, 0, %g)`, titleWeight, titleWeight)

// unasked keeps a MATCH off the questions: cerne ask and the context ring do
// not read them (F-0742), and naming the other columns also runs on an index
// that has none.
const unasked = "{entity_id title body} : "

const (
	rowidsSQL     = `SELECT rowid FROM docs WHERE docs MATCH ?`
	entitySnipSQL = `SELECT snippet(docs, 5, '«', '»', '…', 12) FROM docs WHERE docs MATCH ? AND rowid = ?`
)

// EntityResult is one entity of a search: its best-ranked document (Result),
// every document of it that matched, and how many distinct query terms its
// documents cover. Partial marks a line of the coverage path: no single
// document of it was required to hold every term.
type EntityResult struct {
	Result
	Docs     []string
	Coverage int
	Partial  bool
	Share    float64 // of the query's weight it covers; only in the group in force (F-0750)
	Place    int     // of one SearchLive left out: its line in the list with the abandoned
	best     int64   // rowid of the best document, for its snippet
	asked    string  // the questions of the best document, when read (F-0742)
}

// SearchEntities is SearchBroad with one line per entity (F-0367). Entities
// with every term in one document (exact, bm25 order) come first. When they
// are fewer than limit, the list is filled by coverage: the keywords ORed with
// their stems, entities ordered by the distinct terms their documents cover
// plus those in their title, then bm25 of the best document (title weighted).
// broadened is true when any line is Partial. Explicit FTS5 syntax and
// single-keyword queries stay exact (F-0343).
func SearchEntities(dbPath, query string, limit int) ([]EntityResult, bool, error) {
	res, _, broadened, err := searchEntities(dbPath, query, limit, func(EntityResult) bool { return false })
	return res, broadened, err
}

// SearchLive is SearchEntities without the abandoned entities (F-0746), which
// take no place of the limit; it returns them apart, without snippets: every
// one with all the terms, and those with some of them that come before the
// list is full. The entity whose id is the query is never left out, and an
// abandoned one opens the list.
func SearchLive(dbPath, query string, limit int) (res, gone []EntityResult, broadened bool, err error) {
	id := domain.CanonicalID(query)
	return searchEntities(dbPath, query, limit, func(r EntityResult) bool {
		return domain.Abandoned(r.State) && r.EntityID != id
	})
}

func searchEntities(dbPath, query string, limit int, out func(EntityResult) bool) (_, gone []EntityResult, broadened bool, err error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, nil, false, err
	}
	defer db.Close()

	hits, match, err := exactRows(db, query, "")
	if err != nil {
		return nil, nil, false, err
	}
	res, seen := []EntityResult{}, map[string]bool{}
	id := domain.CanonicalID(query)
	for _, r := range groupRows(hits) {
		seen[r.EntityID] = true
		switch {
		case out(r):
			r.Place = len(seen)
			gone = append(gone, r)
		case r.EntityID == id && domain.Abandoned(r.State):
			res = slices.Insert(res, 0, r)
		default:
			res = append(res, r)
		}
	}
	res = truncate(res, limit)
	if err := fillSnippets(db, match, res); err != nil {
		return nil, nil, false, err
	}
	if len(res) >= limit || UsesFTSSyntax(query) || len(keywordTerms(query)) < 2 {
		return res, gone, false, nil
	}
	ranked, _, match, err := coverageRank(db, searchTerms(query), "", true)
	if err != nil {
		return nil, nil, false, err
	}
	var more []EntityResult
	for _, r := range ranked {
		switch {
		case len(res)+len(more) == limit || seen[r.EntityID]:
		case out(r):
			r.Place = len(res) + len(more) + len(gone) + 1
			gone = append(gone, r)
		default:
			more = append(more, r)
		}
	}
	if err := fillSnippets(db, match, more); err != nil {
		return nil, nil, false, err
	}
	return append(res, more...), gone, len(more) > 0, nil
}

// RankEntities is the coverage ranking of SearchEntities on its own, for a
// natural-language question (cerne ask), whatever punctuation it carries. A
// question with no keyword left falls back to the exact search of the string.
func RankEntities(dbPath, query string, limit int) ([]EntityResult, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	if terms := keywordTerms(query); len(terms) > 0 {
		return coverageEntities(db, terms, limit, false)
	}
	match := unasked + "(" + query + ")"
	hits, err := entityRows(db, match, "")
	if err != nil {
		match = unasked + quotePhrase(query)
		if hits, err = entityRows(db, match, ""); err != nil {
			return nil, err
		}
	}
	res := truncate(groupRows(hits), limit)
	return res, fillSnippets(db, match, res)
}

// activeNotes narrows a ranking to the documents of active notes.
const activeNotes = ` AND kind = 'note' AND state = 'active'`

// RankActiveNotes is the coverage ranking of RankEntities over the active
// notes only, filtered before the cut (E-0005 ring d): the ids of the first
// limit. The index is opened read-only, never built: a missing one answers
// nil, nil, and a busy one ErrBusy.
func RankActiveNotes(dbPath, query string, limit int) ([]string, error) {
	terms := keywordTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	db, err := openReadOnly(dbPath)
	if db == nil || err != nil {
		return nil, err
	}
	defer db.Close()
	res, _, _, err := coverageRank(db, terms, activeNotes, false)
	if err != nil {
		return nil, wrapBusy(err)
	}
	var ids []string
	for _, r := range truncate(res, limit) {
		ids = append(ids, r.EntityID)
	}
	return ids, nil
}

// currentKnowledge narrows a ranking to the knowledge in force (F-0720); a
// research has no state.
const currentKnowledge = ` AND ((kind IN ('note', 'decision', 'runbook') AND state = 'active')
	OR (kind IN ('reference', 'wiki') AND state = 'current') OR kind = 'research')`

// SearchCurrent is the group that opens a search (F-0720): the knowledge in
// force above the floor (aboveFloor), ranked on its own so the cards never
// crowd it out: coverage order, references last, up to limit. A query in FTS5
// syntax, or with no keyword, is matched as written, with no floor.
func SearchCurrent(dbPath, query string, limit int) ([]EntityResult, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var res []EntityResult
	var match string
	if terms := searchTerms(query); len(terms) > 0 && !UsesFTSSyntax(query) {
		terms = terms[:min(len(terms), maxCoverageTerms)]
		var covered map[string]map[int]bool
		res, covered, match, err = coverageRank(db, terms, currentKnowledge, true)
		if err == nil {
			res, err = aboveFloor(db, res, covered, terms)
		}
	} else {
		var hits []rankedRow
		hits, match, err = exactRows(db, query, currentKnowledge)
		res = groupRows(hits)
		for i := range res {
			res[i].Share = 1 // it matches the query as written
		}
	}
	if err != nil {
		return nil, err
	}
	ReferencesLast(res)
	res = truncate(res, limit)
	return res, fillSnippets(db, match, res)
}

// The floor of the group in force (F-0742), chosen on the odd lines of the
// meter's questions. floorShare is the part of the query's weight an entity
// must cover: a higher one hides more right answers than it silences wrong
// ones. A term is broad when more than broadShare of the entities in force,
// and more than broadMin of them (a small base has no broad term), hold it.
const (
	floorShare = 0.2
	broadShare = 0.5
	broadMin   = 3
)

// coveredShare is the part of the query's weight one entity in force must
// cover for the group to open the answer (F-0750); below it the group comes
// after the other results. Tuned on the odd questions of scripts/relevance and
// checked on the even ones: above it knowledge starts to leave the first five.
// It judges the group as shown, after the cut: an entry left out may cover more,
// but bringing it in halved the warnings on questions with no answer, for
// entries that held one rare word.
const coveredShare = 0.6

// CoversQuery is whether an entity of the group covers most of the query.
func CoversQuery(group []EntityResult) bool {
	return slices.ContainsFunc(group, func(r EntityResult) bool { return r.Share >= coveredShare })
}

// currentCountSQL counts the entities in force.
const currentCountSQL = `SELECT count(DISTINCT entity_id) FROM docs WHERE 1=1` + currentKnowledge

// aboveFloor keeps, in order, the entities of res that cover floorShare of
// the weight of terms and at least one term that is not broad.
func aboveFloor(db *sql.DB, res []EntityResult, covered map[string]map[int]bool, terms []string) ([]EntityResult, error) {
	weigh, _, err := weighTerms(db, currentCountSQL, covered, terms)
	if err != nil {
		return nil, err
	}
	share := map[string]float64{}
	res = slices.DeleteFunc(res, func(r EntityResult) bool {
		s, narrow := weigh(r.EntityID)
		share[r.EntityID] = s
		return !narrow || s < floorShare
	})
	for i := range res {
		res[i].Share = share[res[i].EntityID]
		res[i].Partial = res[i].Coverage < len(terms)
	}
	return res, nil
}

// weighTerms weighs each term by its rarity (the bm25 idf) among the entities
// countSQL counts, one nobody holds the most. weigh says, of one entity, the
// part of the whole weight it covers and whether one of its terms is not
// broad; weight is each term's.
func weighTerms(db *sql.DB, countSQL string, covered map[string]map[int]bool, terms []string) (weigh func(id string) (share float64, narrow bool), weight []float64, err error) {
	var total int
	if err := db.QueryRow(countSQL).Scan(&total); err != nil {
		return nil, nil, err
	}
	df := make([]int, len(terms))
	for id, set := range covered {
		for i := range set {
			if id != "" { // "" holds the documents the filter left out
				df[i]++
			}
		}
	}
	weight = make([]float64, len(terms))
	sum := 0.0
	for i, d := range df {
		weight[i] = math.Log(1 + (float64(total-d)+0.5)/(float64(d)+0.5))
		sum += weight[i]
	}
	return func(id string) (float64, bool) {
		held, narrow := 0.0, false
		for i, w := range weight {
			if covered[id][i] {
				held += w
				narrow = narrow || df[i] <= broadMin || float64(df[i]) <= broadShare*float64(total)
			}
		}
		return held / sum, narrow
	}, weight, nil
}

// ReferencesLast orders the group in force: notes, decisions, runbooks and
// research before the references, each band keeping its order.
func ReferencesLast(res []EntityResult) {
	sort.SliceStable(res, func(i, j int) bool { return res[i].Kind != "reference" && res[j].Kind == "reference" })
}

// exactRows matches query (matchOf) over the documents filter admits, retried
// as one quoted phrase when FTS5 rejects it (the Search fallback); it returns
// the MATCH string that worked.
func exactRows(db *sql.DB, query, filter string) ([]rankedRow, string, error) {
	match := matchOf(query)
	if hits, err := entityRows(db, match, filter); err == nil {
		return hits, match, nil
	}
	match = quotePhrase(query)
	hits, err := entityRows(db, match, filter)
	return hits, match, err
}

// coverageEntities ORs terms (each with its stem prefix) and orders the
// entities by how many distinct terms their documents cover plus how many
// are in their title, bm25 order breaking ties.
func coverageEntities(db *sql.DB, terms []string, limit int, asked bool) ([]EntityResult, error) {
	res, _, match, err := coverageRank(db, terms, "", asked)
	if err != nil {
		return nil, err
	}
	res = truncate(res, limit)
	return res, fillSnippets(db, match, res)
}

// coverageRank is coverageEntities without the cut and the snippets, over the
// documents filter (an SQL "AND …" suffix, "" for all) admits; it also returns
// the indexes of the terms each entity covers (under "", documents the filter
// left out) and the MATCH string the snippets need. asked also matches the
// notes' questions (F-0742), counted like the title.
func coverageRank(db *sql.DB, terms []string, filter string, asked bool) ([]EntityResult, map[string]map[int]bool, string, error) {
	if len(terms) > maxCoverageTerms {
		terms = terms[:maxCoverageTerms]
	}
	parts := make([]string, len(terms))
	for i, t := range terms {
		parts[i] = termQuery(t)
		if !asked {
			parts[i] = unasked + "(" + parts[i] + ")"
		}
	}
	match := strings.Join(parts, " OR ")
	hits, err := rankedRows(db, match, filter, asked)
	if err != nil {
		return nil, nil, "", err
	}
	entityOf := make(map[int64]string, len(hits))
	for _, h := range hits {
		entityOf[h.rowid] = h.EntityID
	}
	covered := map[string]map[int]bool{} // entity -> indexes of the terms it covers
	for i, p := range parts {
		if err := markCoverage(db, p, i, entityOf, covered); err != nil {
			return nil, nil, "", err
		}
	}
	res := groupRows(hits)
	score := make(map[string]int, len(res))
	for i := range res {
		res[i].Coverage = len(covered[res[i].EntityID])
		res[i].Partial = true
		score[res[i].EntityID] = res[i].Coverage + titleHits(res[i].Title+"\n"+res[i].asked, terms)
	}
	sort.SliceStable(res, func(i, j int) bool { return score[res[i].EntityID] > score[res[j].EntityID] })
	return res, covered, match, nil
}

// titleHits counts the terms whose word, or stem as a prefix, is in title
// (camelCase parts included).
func titleHits(title string, terms []string) int {
	var words []string
	for _, tok := range identifier.FindAllString(title, -1) {
		words = append(words, slug.Fold(tok))
		if parts := splitCamel(tok); len(parts) > 1 {
			for _, p := range parts {
				words = append(words, slug.Fold(p))
			}
		}
	}
	for _, tok := range strings.FieldsFunc(slug.Fold(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		words = append(words, tok)
	}
	n := 0
	for _, t := range terms {
		f := slug.Fold(t)
		s := stem(f)
		for _, w := range words {
			if w == f || (s != f && strings.HasPrefix(w, s)) {
				n++
				break
			}
		}
	}
	return n
}

// rankedRow is a matching document in bm25 order, without its snippet.
type rankedRow struct {
	rowid int64
	Result
	asked string
}

func entityRows(db *sql.DB, match, filter string) ([]rankedRow, error) {
	return rankedRows(db, match, filter, false)
}

// rankedRows is entityRows reading, when asked, each document's questions.
func rankedRows(db *sql.DB, match, filter string, asked bool) ([]rankedRow, error) {
	column := "''"
	if asked {
		column = "coalesce(questions, '')" // NULL: a row an older cerne wrote
	}
	rows, err := db.Query(fmt.Sprintf(entityRowsSQL, column, filter), match)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rankedRow
	for rows.Next() {
		var r rankedRow
		if err := rows.Scan(&r.rowid, &r.EntityID, &r.Kind, &r.Doc, &r.State, &r.Title, &r.SupersededBy, &r.asked); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// markCoverage records term i as covered by the entity of every document
// matching it. Only rowids are read: the entity comes from entityOf, built from
// the OR query that every term's documents are part of.
func markCoverage(db *sql.DB, match string, i int, entityOf map[int64]string, covered map[string]map[int]bool) error {
	rows, err := db.Query(rowidsSQL, match)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rowid int64
		if err := rows.Scan(&rowid); err != nil {
			return err
		}
		id := entityOf[rowid]
		if covered[id] == nil {
			covered[id] = map[int]bool{}
		}
		covered[id][i] = true
	}
	return rows.Err()
}

// docOrder is the display order of a feature's documents in Docs.
var docOrder = map[string]int{"spec": 0, "plan": 1, "result": 2, "errata": 3}

// groupRows groups hits (bm25 order) by entity: the first row of an entity is
// its best document, the others only add to Docs (in docOrder).
func groupRows(hits []rankedRow) []EntityResult {
	var out []EntityResult
	at := map[string]int{}
	for _, h := range hits {
		i, ok := at[h.EntityID]
		if !ok {
			i = len(out)
			at[h.EntityID] = i
			out = append(out, EntityResult{Result: h.Result, Docs: []string{}, best: h.rowid, asked: h.asked})
		}
		if h.Doc != "" {
			out[i].Docs = append(out[i].Docs, h.Doc)
		}
	}
	for i := range out {
		docs := out[i].Docs
		sort.SliceStable(docs, func(a, b int) bool { return rankDoc(docs[a]) < rankDoc(docs[b]) })
	}
	if out == nil {
		out = []EntityResult{}
	}
	return out
}

func truncate(res []EntityResult, limit int) []EntityResult {
	if limit >= 0 && len(res) > limit {
		return res[:limit]
	}
	return res
}

// fillSnippets sets each result's snippet from its best document for match.
func fillSnippets(db *sql.DB, match string, res []EntityResult) error {
	for i := range res {
		if err := db.QueryRow(entitySnipSQL, match, res[i].best).Scan(&res[i].Snippet); err != nil {
			return err
		}
	}
	return nil
}

func rankDoc(doc string) int {
	if r, ok := docOrder[doc]; ok {
		return r
	}
	return len(docOrder)
}

// NoteMatch is what a text says of one active note: the part of the text's
// weight it covers, whether one of the words it holds is not broad, and those
// words, the rarest first.
type NoteMatch struct {
	ID     string
	Share  float64
	Narrow bool
	Words  []string
}

const activeCountSQL = `SELECT count(DISTINCT entity_id) FROM docs WHERE 1=1` + activeNotes

// MatchActiveNotes is every active note that holds a word of query, ranked as
// RankActiveNotes over the words the floor of SearchCurrent weighs, with that
// measure of each (F-0765). The index is opened read-only, never built.
func MatchActiveNotes(dbPath, query string) ([]NoteMatch, error) {
	terms := searchTerms(query)
	if len(terms) == 0 {
		return nil, nil
	}
	terms = terms[:min(len(terms), maxCoverageTerms)]
	db, err := openReadOnly(dbPath)
	if db == nil || err != nil {
		return nil, err
	}
	defer db.Close()
	res, covered, _, err := coverageRank(db, terms, activeNotes, false)
	if err != nil {
		return nil, wrapBusy(err)
	}
	weigh, weight, err := weighTerms(db, activeCountSQL, covered, terms)
	if err != nil {
		return nil, wrapBusy(err)
	}
	var out []NoteMatch
	for _, r := range res {
		var held []int
		for i := range terms {
			if covered[r.EntityID][i] {
				held = append(held, i)
			}
		}
		slices.SortStableFunc(held, func(a, b int) int { return cmp.Compare(weight[b], weight[a]) })
		m := NoteMatch{ID: r.EntityID}
		m.Share, m.Narrow = weigh(r.EntityID)
		for _, i := range held {
			m.Words = append(m.Words, terms[i])
		}
		out = append(out, m)
	}
	return out, nil
}
