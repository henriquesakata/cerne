package index

import (
	"errors"
	"slices"
)

// experiencesMarkSQL records that the index was built knowing experience
// documents (F-0697): one built before has none for any card.
const experiencesMarkSQL = `INSERT OR REPLACE INTO meta (key, value) VALUES ('experiences', '1')`

// errNoExperiences makes Update fail on an index built before F-0697, so the
// caller falls back to a whole Rebuild.
var errNoExperiences = errors.New("index predates experiences; rebuild it")

// ExperienceIDs are the cards with an experience document, those matching q
// when it is not empty.
func ExperienceIDs(dbPath, q string) ([]string, error) {
	var ids []string
	if q != "" {
		res, err := Search(dbPath, q, 5000)
		if err != nil {
			return nil, err
		}
		for _, r := range res {
			if r.Doc == "experience" && !slices.Contains(ids, r.EntityID) {
				ids = append(ids, r.EntityID)
			}
		}
		return ids, nil
	}
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT entity_id FROM docs WHERE doc = 'experience'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
