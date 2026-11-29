package index

import (
	"database/sql"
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
	stmt, err := tx.Prepare(insertPassageSQL)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		for _, p := range splitPassages(r.body) {
			split := 0
			if p.split {
				split = 1
			}
			if _, err := stmt.Exec(r.entityID, r.doc, p.pos, split, p.text); err != nil {
				return err
			}
		}
	}
	return nil
}
