package index

import (
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
)

// The files a delivered feature changed (F-0672) live in a plain table next to
// the FTS docs, like note_when: the paths its result cites in the "What
// changed" section, one row each. A result with the section and no path leaves
// one row with an empty path, so the table also counts the results that have
// the section. The task package reads the table; it never opens a result.
const (
	dropFilesSQL   = `DROP TABLE IF EXISTS feature_files`
	createFilesSQL = `CREATE TABLE feature_files (entity_id TEXT, path TEXT)`
	// covers the one query of the task package, grouped by path
	createFilesIndexSQL = `CREATE INDEX feature_files_path ON feature_files (path, entity_id)`
)

// errNoFilesTable makes Update fail on an index built before F-0672, so the
// caller falls back to a whole Rebuild.
var errNoFilesTable = errors.New("index predates changed files; rebuild it")

// resultFiles are the distinct paths a result cites in its "What changed"
// section, in any docs language: nil when it has none, [""] when it has the
// section with no path.
func resultFiles(body string) []string {
	var sec []byte
	for _, l := range doclang.Langs() {
		if sec = doccheck.SectionBody([]byte(body), "## "+doclang.Sections(doclang.Result, l)[2]); sec != nil {
			break
		}
	}
	if sec == nil {
		return nil
	}
	var out []string
	for _, c := range doccheck.CitedPathLines(string(sec)) {
		if !slices.Contains(out, c.Path) {
			out = append(out, c.Path)
		}
	}
	if out == nil {
		return []string{""}
	}
	return out
}

// deliveredResult reports whether a feature row is the result of a delivered
// feature, the only rows that feed feature_files.
func deliveredResult(kind, doc, state string) bool {
	return kind == "feature" && doc == "result" && (state == string(domain.StateImplemented) || state == string(domain.StateDone))
}

func insertFilesRows(tx *sql.Tx, rows []row) error {
	stmt, err := tx.Prepare(`INSERT INTO feature_files (entity_id, path) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		if !deliveredResult(r.kind, r.doc, r.state) {
			continue
		}
		for _, p := range resultFiles(r.body) {
			if _, err := stmt.Exec(r.entityID, p); err != nil {
				return err
			}
		}
	}
	return nil
}

// ChangedFiles reads feature_files read-only: each path with the ids of the
// delivered features that cite it (sorted), and n, the delivered results with
// the section. A missing index, or one built before the table, answers
// nil, 0, nil.
func ChangedFiles(dbPath string) (cites map[string][]string, n int, err error) {
	db, err := openReadOnly(dbPath)
	if db == nil || err != nil {
		return nil, 0, err
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT count(DISTINCT entity_id) FROM feature_files`).Scan(&n); err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, 0, nil
		}
		return nil, 0, wrapBusy(err)
	}
	rows, err := db.Query(`SELECT path, group_concat(entity_id) FROM feature_files WHERE path != '' GROUP BY path`)
	if err != nil {
		return nil, 0, wrapBusy(err)
	}
	defer rows.Close()
	cites = map[string][]string{}
	for rows.Next() {
		var p, ids string
		if err := rows.Scan(&p, &ids); err != nil {
			return nil, 0, wrapBusy(err)
		}
		list := strings.Split(ids, ",")
		slices.Sort(list)
		cites[p] = list
	}
	return cites, n, wrapBusy(rows.Err())
}
