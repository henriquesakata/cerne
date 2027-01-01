package index

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
)

const (
	passageWindow  = 300 // words per window
	passageStride  = 250 // window start step: 50 words of overlap
	passageMinLong = 400 // a document above this many words is windowed

	dropPassagesSQL   = `DROP TABLE IF EXISTS passages`
	createPassagesSQL = `CREATE VIRTUAL TABLE passages USING fts5(entity_id UNINDEXED, doc UNINDEXED, pos UNINDEXED, split UNINDEXED, body)`
	insertPassageSQL  = `INSERT INTO passages (entity_id, doc, pos, split, body) VALUES (?, ?, ?, ?, ?)`
)

var wordRun = regexp.MustCompile(`\S+`)

// passage is one retrievable unit of a document: the whole body when short
// (split false), else an overlapping window starting at word pos.
type passage struct {
	pos   int
	split bool
	text  string
}

// splitPassages cuts body into units, keeping the original whitespace of the
// text it slices.
func splitPassages(body string) []passage {
	spans := wordRun.FindAllStringIndex(body, -1)
	n := len(spans)
	switch {
	case n == 0:
		return nil
	case n <= passageMinLong:
		return []passage{{text: strings.TrimSpace(body)}}
	}
	var out []passage
	for start := 0; ; start += passageStride {
		end := min(start+passageWindow, n)
		out = append(out, passage{pos: start, split: true, text: body[spans[start][0]:spans[end-1][1]]})
		if end == n {
			return out
		}
	}
}

func insertPassages(tx *sql.Tx, rows []row) error {
	ins, err := newRowInserter(tx, "passages", insertPassageSQL)
	if err != nil {
		return err
	}
	defer ins.Close()
	for _, r := range rows {
		for _, p := range splitPassages(r.body) {
			split := 0
			if p.split {
				split = 1
			}
			if err := ins.add(r.entityID, r.entityID, r.doc, p.pos, split, p.text); err != nil {
				return err
			}
		}
	}
	return nil
}

// Passage is a window TopPassages picked for an entity.
type Passage struct {
	Text string
	Pos  int // start, in words
}

// TopPassages returns up to n passages of entityID best matching query's
// keywords (bm25 order). An entity none of whose passages match (it was found
// by its title) yields its first passage.
func TopPassages(dbPath, entityID, query string, n int) ([]Passage, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	terms := keywordTerms(query)
	if len(terms) > maxCoverageTerms {
		terms = terms[:maxCoverageTerms]
	}
	if len(terms) > 0 {
		parts := make([]string, len(terms))
		for i, t := range terms {
			parts[i] = termQuery(t)
		}
		out, err := queryPassages(db, `SELECT body, CAST(pos AS INTEGER) FROM passages
			WHERE passages MATCH ? AND entity_id = ? ORDER BY rank LIMIT ?`, strings.Join(parts, " OR "), entityID, n)
		if err != nil || len(out) > 0 {
			return out, err
		}
	}
	return queryPassages(db, `SELECT body, CAST(pos AS INTEGER) FROM passages
		WHERE entity_id = ? ORDER BY rowid LIMIT 1`, entityID)
}

func queryPassages(db *sql.DB, q string, args ...any) ([]Passage, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Passage
	for rows.Next() {
		var p Passage
		if err := rows.Scan(&p.Text, &p.Pos); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// EntityResults returns the display fields (kind, state, title, superseded_by)
// of each id's first document; ids the index does not have are left out.
func EntityResults(dbPath string, ids []string) (map[string]Result, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	out := make(map[string]Result, len(ids))
	for _, id := range ids {
		r := Result{EntityID: id}
		err := db.QueryRow(`SELECT kind, state, title, superseded_by FROM docs WHERE entity_id = ? ORDER BY rowid LIMIT 1`, id).
			Scan(&r.Kind, &r.State, &r.Title, &r.SupersededBy)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = r
	}
	return out, nil
}
