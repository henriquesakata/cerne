package index

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Card is what the index knows of a delivered card (F-0800).
type Card struct {
	Experience string   // the experience document (F-0697), "" when nothing was measured
	Paths      []string // the files its spec and plan cite
	Lesson     bool     // a critic major, a lost Gauntlet round or rework
	Precedent  []byte   // what a package shows of it, without its notes; nil when it cannot be read
	Words      []string // the distinct words of its title and problem, in order
	Served     []string // the notes that served it
}

// The delivered cards, one row each. The precedent, the longest column, comes
// last: a read of the others does not touch its pages.
const (
	dropCardsSQL   = `DROP TABLE IF EXISTS delivered`
	createCardsSQL = `CREATE TABLE delivered (id TEXT PRIMARY KEY, paths TEXT, lesson INTEGER, precedent TEXT)`
	// hasCardsSQL is 1 when the index has every delivered card: the tables, and
	// the mark setHead leaves at the head last indexed. An older cerne that
	// writes to the same index moves indexed_head without the mark, as in
	// hasQuestionsSQL. Whoever changes what a Card holds, the fields of its
	// precedent or the rule of its words included, gives the mark another name:
	// that is what rebuilds the indexes built until then.
	hasCardsSQL = `SELECT (SELECT count(*) FROM sqlite_master WHERE name IN ('delivered', 'similar_cards', 'similar_words')) = 3
		AND (SELECT value FROM meta WHERE key = 'indexed_head') IS (SELECT value FROM meta WHERE key = 'cards_head')`
)

// errNoCards makes Update fail on an index without them, so the caller rebuilds
// it whole.
var errNoCards = errors.New("index lacks the delivered cards; rebuild it")

// updateCards replaces the delivered cards among ids by the ones in rows.
func updateCards(tx *sql.Tx, ids []string, rows []row) error {
	for _, id := range ids {
		if _, err := tx.Exec(`DELETE FROM delivered WHERE id = ?`, id); err != nil {
			return err
		}
	}
	for _, r := range rows {
		if r.card == nil {
			continue
		}
		paths, err := json.Marshal(r.card.Paths)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO delivered (id, paths, lesson, precedent) VALUES (?, ?, ?, ?)`,
			r.entityID, string(paths), r.card.Lesson, string(r.card.Precedent)); err != nil {
			return err
		}
	}
	return updateSimilar(tx, ids, rows)
}

// openCards opens the index at dbPath for reading the delivered cards; ok is
// false when it cannot say all of them: none, an older one, a busy one.
func openCards(dbPath string) (db *sql.DB, ok bool) {
	db, err := openReadOnly(dbPath)
	if db == nil || err != nil {
		return nil, false
	}
	var has int
	if err := db.QueryRow(hasCardsSQL).Scan(&has); err != nil || has == 0 {
		db.Close()
		return nil, false
	}
	return db, true
}

// Cards are the delivered cards by id, with their paths and whether they hold a
// lesson. It never builds the index: ok is false when it cannot answer.
func Cards(dbPath string) (cards map[string]Card, ok bool) {
	db, ok := openCards(dbPath)
	if !ok {
		return nil, false
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, paths, lesson FROM delivered`)
	if err != nil {
		return nil, false
	}
	defer rows.Close()
	cards = map[string]Card{}
	for rows.Next() {
		var id, paths string
		var c Card
		if rows.Scan(&id, &paths, &c.Lesson) != nil || json.Unmarshal([]byte(paths), &c.Paths) != nil {
			return nil, false
		}
		cards[id] = c
	}
	return cards, rows.Err() == nil
}

// Precedents are the stored precedents of the delivered cards ids, without the
// ones that could not be read.
func Precedents(dbPath string, ids []string) map[string][]byte {
	db, ok := openCards(dbPath)
	if !ok {
		return nil
	}
	defer db.Close()
	marks := strings.Join(slices.Repeat([]string{"?"}, len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := db.Query(`SELECT id, precedent FROM delivered WHERE precedent != '' AND id IN (`+marks+`)`, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var id string
		var raw []byte
		if rows.Scan(&id, &raw) == nil {
			out[id] = raw
		}
	}
	return out
}
