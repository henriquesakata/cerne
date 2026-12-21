package index

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
)

// Declared note triggers (F-0457) live in a plain table next to the FTS docs:
// one row per trigger of an active note. The hooks read every row and match
// in Go — reading the entities from the clone instead cost 46 ms with 1,000
// notes, past the hook budget.
const (
	dropWhenSQL   = `DROP TABLE IF EXISTS note_when`
	createWhenSQL = `CREATE TABLE note_when (entity_id TEXT, title TEXT, trig TEXT)`
	// The caveats' triggers (F-0699): same shape, their own table, so the
	// note readers never see a caveat.
	dropCaveatWhenSQL   = `DROP TABLE IF EXISTS caveat_when`
	createCaveatWhenSQL = `CREATE TABLE caveat_when (entity_id TEXT, title TEXT, trig TEXT)`
)

// whenTable is the trigger table of an entity id: caveat_when for a CV-,
// note_when otherwise.
func whenTable(id string) string {
	if strings.HasPrefix(id, "CV-") {
		return "caveat_when"
	}
	return "note_when"
}

// errNoWhenTable makes Update fail on an index built before F-0457, so the
// caller falls back to a whole Rebuild.
var errNoWhenTable = errors.New("index predates note triggers; rebuild it")

// TriggerHit is one declared trigger of an active note.
type TriggerHit struct {
	ID, Title, Trig string
}

func insertWhenRows(tx *sql.Tx, rows []row) error {
	for _, r := range rows {
		for _, trig := range r.when {
			if _, err := tx.Exec(`INSERT INTO `+whenTable(r.entityID)+` (entity_id, title, trig) VALUES (?, ?, ?)`, r.entityID, r.title, trig); err != nil {
				return err
			}
		}
	}
	return nil
}

// NoteTriggers returns every declared trigger of the active notes. Like
// PhraseNotes it opens the index read-only with a short busy timeout (a hook
// must never wait on a rebuild); a missing index, or one built before the
// table existed, yields nil, nil.
func NoteTriggers(ctx context.Context, dbPath string) ([]TriggerHit, error) {
	return triggers(ctx, dbPath, "note_when")
}

// CaveatTriggers returns every declared trigger of the active caveats
// (F-0699), with NoteTriggers' contract: nil, nil without an index or on one
// built before the table existed.
func CaveatTriggers(ctx context.Context, dbPath string) ([]TriggerHit, error) {
	return triggers(ctx, dbPath, "caveat_when")
}

func triggers(ctx context.Context, dbPath, table string) ([]TriggerHit, error) {
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: dbPath, RawQuery: "mode=ro&_pragma=busy_timeout(50)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT entity_id, title, trig FROM `+table)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, wrapBusy(err)
	}
	defer rows.Close()
	var out []TriggerHit
	for rows.Next() {
		var h TriggerHit
		if err := rows.Scan(&h.ID, &h.Title, &h.Trig); err != nil {
			return nil, wrapBusy(err)
		}
		out = append(out, h)
	}
	return out, wrapBusy(rows.Err())
}
