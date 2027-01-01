package index

import (
	"database/sql"
	"errors"
)

// Where the rows of each document are (F-0822). An FTS5 table finds a row by
// its rowid; by any other column it reads the whole table, tens of MB. So
// whoever inserts a row writes its place here.
const (
	dropEntityRowsSQL   = `DROP TABLE IF EXISTS entity_rows`
	createEntityRowsSQL = `CREATE TABLE entity_rows (entity_id TEXT, tbl TEXT, row INTEGER, PRIMARY KEY (entity_id, tbl, row)) WITHOUT ROWID`
	entitiesSQL         = `SELECT DISTINCT entity_id FROM entity_rows`
	// hasEntityRowsSQL is 1 when the places are of this index: the table, and the
	// mark setHead leaves at the head last indexed, as in hasCardsSQL.
	hasEntityRowsSQL = `SELECT (SELECT count(*) FROM sqlite_master WHERE name = 'entity_rows') = 1
		AND (SELECT value FROM meta WHERE key = 'indexed_head') IS (SELECT value FROM meta WHERE key = 'rows_head')`
)

// errNoEntityRows makes Update fail on an index that does not say where its rows
// are, or says it wrong, so the caller rebuilds it whole.
var errNoEntityRows = errors.New("index does not know its rows; rebuild it")

// idColumns names, in each FTS table, the column with the id of the document.
var idColumns = map[string]string{"docs": "entity_id", "passages": "entity_id", "works_fts": "work_id"}

// deleteRowSQL takes the rowid and the id of the document: a place that became
// another document's deletes nothing.
func deleteRowSQL(table string) string {
	return `DELETE FROM ` + table + ` WHERE rowid = ? AND ` + idColumns[table] + ` = ?`
}

// removeRows deletes every row of the document id from the FTS tables. A row
// that is not where it was written is errNoEntityRows: an older cerne moved it
// and left the marks right, by taking the clone to another commit and back.
func removeRows(tx *sql.Tx, id string) error {
	places, err := rowsOf(tx, id)
	if err != nil {
		return err
	}
	for _, p := range places {
		res, err := tx.Exec(deleteRowSQL(p.table), p.row, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(errNoEntityRows, err)
		}
	}
	_, err = tx.Exec(`DELETE FROM entity_rows WHERE entity_id = ?`, id)
	return err
}

type rowPlace struct {
	table string
	row   int64
}

func rowsOf(tx *sql.Tx, id string) ([]rowPlace, error) {
	rows, err := tx.Query(`SELECT tbl, row FROM entity_rows WHERE entity_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rowPlace
	for rows.Next() {
		var p rowPlace
		if err := rows.Scan(&p.table, &p.row); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// rowInserter inserts into one FTS table and writes down where each row went.
type rowInserter struct {
	table       string
	text, place *sql.Stmt
}

func newRowInserter(tx *sql.Tx, table, insertSQL string) (*rowInserter, error) {
	text, err := tx.Prepare(insertSQL)
	if err != nil {
		return nil, err
	}
	place, err := tx.Prepare(`INSERT INTO entity_rows (entity_id, tbl, row) VALUES (?, ?, ?)`)
	if err != nil {
		text.Close()
		return nil, err
	}
	return &rowInserter{table, text, place}, nil
}

func (r *rowInserter) Close() {
	r.text.Close()
	r.place.Close()
}

// add inserts one row of the document id, whose columns are values.
func (r *rowInserter) add(id string, values ...any) error {
	res, err := r.text.Exec(values...)
	if err != nil {
		return err
	}
	row, err := res.LastInsertId()
	if err != nil {
		return err
	}
	_, err = r.place.Exec(id, r.table, row)
	return err
}
