package index

import (
	"database/sql"
	"errors"
)

// experiencesMarkSQL records that the index was built knowing experience
// documents (F-0697), with the learnings in them (F-0720, value 2): one built
// before is rebuilt once.
const (
	experiencesMarkSQL = `INSERT OR REPLACE INTO meta (key, value) VALUES ('experiences', '2')`
	hasExperiencesSQL  = `SELECT count(*) FROM meta WHERE key = 'experiences' AND value = '2'`
)

// errNoExperiences makes Update fail on an index built before F-0697, so the
// caller falls back to a whole Rebuild.
var errNoExperiences = errors.New("index predates experiences; rebuild it")

// ExperienceIDs are the cards with an experience document, those matching q
// when it is not empty.
func ExperienceIDs(dbPath, q string) ([]string, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if q == "" {
		return experienceQuery(db, `SELECT entity_id FROM docs WHERE doc = 'experience'`)
	}
	const match = `SELECT entity_id FROM docs WHERE docs MATCH ? AND doc = 'experience' ORDER BY rank`
	ids, err := experienceQuery(db, match, q)
	if err != nil { // FTS5 syntax in a plain term: retry as one phrase, like Search
		return experienceQuery(db, match, quotePhrase(q))
	}
	return ids, nil
}

func experienceQuery(db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
