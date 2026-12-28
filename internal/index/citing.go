package index

import (
	"regexp"
	"slices"

	"github.com/henriquesakata/cerne/internal/domain"
)

// liveCitingSQL finds the words of an id in the documents that are not
// history. A research has no state.
const liveCitingSQL = `SELECT entity_id, title, body FROM docs
	WHERE docs MATCH ? AND (kind = 'research' OR state IN ('active', 'current', 'candidate', 'approved', 'in_development', 'implemented'))`

// LiveCiting is, per id, the live entities whose title or text cites it, by id
// and once each (F-0724): the active, the current and the cards up to the
// person's acceptance. An accepted card and whatever was replaced are history.
func LiveCiting(dbPath string, ids []string) (map[string][]string, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	out := map[string][]string{}
	for _, id := range ids {
		// the tokenizer drops the dash and the case: "n 0001" matches too
		literal := regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])_*` + regexp.QuoteMeta(id) + `_*([^A-Za-z0-9_]|$)`)
		rows, err := db.Query(liveCitingSQL, "{title body} : "+quotePhrase(id))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var by, title, body string
			if err := rows.Scan(&by, &title, &body); err != nil {
				rows.Close()
				return nil, err
			}
			if by != id && !slices.Contains(out[id], by) && (literal.MatchString(domain.WithoutBaseIDs(title)) || literal.MatchString(domain.WithoutBaseIDs(body))) {
				out[id] = append(out[id], by)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		slices.Sort(out[id])
	}
	return out, nil
}
