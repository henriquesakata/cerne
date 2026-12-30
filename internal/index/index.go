// Package index maintains the local SQLite FTS5 full-text index over the
// ENTIRE backend history — superseded and rejected entities included. The
// materialized .docs/ tree shows only current state; this index is how the
// rest is found. It is derived data: drop the file and Rebuild restores it.
package index

import (
	"cmp"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	_ "modernc.org/sqlite" // database/sql driver "sqlite" (pure Go, no cgo)

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// featureDocFilenames are the per-feature lifecycle documents indexed as
// individual rows, mirroring the materialize order. The errata (F-0367) is one
// more row (doc = "errata"), read from content/errata/<id>.md.
var featureDocFilenames = []string{"spec.md", "plan.md", "result.md"}

const (
	dropTableSQL  = `DROP TABLE IF EXISTS docs`
	dropMetaSQL   = `DROP TABLE IF EXISTS meta`
	createMetaSQL = `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`
	// entity_id, title, body and questions are searchable; the remaining columns
	// are metadata carried along for display only. questions (F-0742) is last,
	// so the body keeps its place.
	createTableSQL = `CREATE VIRTUAL TABLE docs USING fts5(
		entity_id, kind UNINDEXED, doc UNINDEXED, state UNINDEXED,
		title, body, superseded_by UNINDEXED, questions)`
	insertSQL = `INSERT INTO docs (entity_id, kind, doc, state, title, body, superseded_by, questions)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	// 5 is the body column; rank is bm25 with default weights.
	searchSQL = `SELECT entity_id, kind, doc, state, title,
		snippet(docs, 5, '«', '»', '…', 12), superseded_by
		FROM docs WHERE docs MATCH ?%s ORDER BY rank LIMIT ?`
)

// Schema names the layout Rebuild writes, derived from its own statements, so
// an index another version of cerne built is never read as this one's
// (F-0763: the index of a linked copy carries it in its file name).
func Schema() string {
	sum := sha256.Sum256([]byte(createTableSQL + createMetaSQL + createWhenSQL + createCaveatWhenSQL +
		createPassagesSQL + createWorksSQL + experiencesMarkSQL +
		createCardsSQL + createSimilarCardsSQL + createSimilarWordsSQL))
	return hex.EncodeToString(sum[:4])
}

// DeliveredCard, called once per Rebuild or Update, returns the function that
// gives what the index keeps of a delivered card: it reads the events and the
// notes once for the whole batch. The app layer sets it: a card's experience
// (F-0697) and precedent (F-0800) are computed from events, cost anchors and
// notes, which this package sits below. Nil indexes none.
var DeliveredCard func(repoDir string) func(f store.Feature) Card

// deliveredOf is DeliveredCard made once, on first use, for one collection of rows.
func deliveredOf(repoDir string) func() func(store.Feature) Card {
	var card func(store.Feature) Card
	var made bool
	return func() func(store.Feature) Card {
		if !made && DeliveredCard != nil {
			card, made = DeliveredCard(repoDir), true
		}
		return card
	}
}

// row is one document to be inserted by Rebuild.
type row struct {
	entityID, kind, doc, state, title, body, supersededBy string
	when                                                  []string // an active note's declared triggers (F-0457)
	questions                                             string   // one per line (F-0742, F-0750)
	card                                                  *Card    // on the first row of a delivered card (F-0800)
}

// Result is one search hit, ordered by bm25 rank.
type Result struct {
	EntityID     string
	Kind         string // feature | decision | reference
	Doc          string // spec | plan | result | doc | "" (title-only row)
	State        string
	Title        string
	Snippet      string
	SupersededBy string // set on superseded features/decisions
}

// layoutSQL drops and creates every table of the index.
var layoutSQL = []string{
	dropTableSQL, createTableSQL, dropPassagesSQL, createPassagesSQL, dropWorksSQL, createWorksSQL,
	dropMetaSQL, createMetaSQL, dropWhenSQL, createWhenSQL, dropCaveatWhenSQL, createCaveatWhenSQL, dropCardsSQL, createCardsSQL,
	dropSimilarCardsSQL, createSimilarCardsSQL, dropSimilarWordsSQL, createSimilarWordsSQL,
}

// Rebuild drops and recreates the FTS index at dbPath from the backend at
// repoDir. Every entity is indexed regardless of state: features get one row
// per existing lifecycle doc (spec/plan/result), decisions and references one
// row for their content doc; entities without any content doc still get one
// title-only row (doc="", empty body). The whole rebuild runs in a single
// transaction.
func Rebuild(repoDir, dbPath string, syncedAt time.Time) error {
	defer telemetry.IndexWork(true)()
	rebuiltAt := cmp.Or(syncedAt, time.Now()) // a search passes the prior sync: never newer than the build
	if syncedAt.IsZero() {
		// No pull time: the clone's last fetch is when it matched the backend.
		syncedAt, _ = gitback.FetchedAt(repoDir)
	}
	head := cloneHead(repoDir)
	rows, workRows, err := collectAll(repoDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return err
	}
	db, err := openDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range layoutSQL {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	// An index built before F-0682 still has feature_files: clear it.
	if _, err := tx.Exec(`DROP TABLE IF EXISTS feature_files`); err != nil {
		return err
	}
	if err := setTimes(tx, syncedAt, rebuiltAt); err != nil {
		return err
	}
	if err := insertRows(tx, rows); err != nil {
		return err
	}
	if err := insertWhenRows(tx, rows); err != nil {
		return err
	}
	if err := insertPassages(tx, rows); err != nil {
		return err
	}
	if err := insertWorkRows(tx, workRows); err != nil {
		return err
	}
	if err := updateCards(tx, nil, rows); err != nil {
		return err
	}
	if err := setHead(tx, head); err != nil {
		return err
	}
	if _, err := tx.Exec(experiencesMarkSQL); err != nil {
		return err
	}
	return tx.Commit()
}

// collectAll reads what a whole build indexes.
func collectAll(repoDir string) ([]row, []workRow, error) {
	rows, err := collectRows(repoDir)
	if err != nil {
		return nil, nil, err
	}
	works, err := collectWorkRows(repoDir)
	return rows, works, err
}

// collectFor reads what an update of ids indexes.
func collectFor(repoDir string, ids []string) ([]row, []workRow, error) {
	rows, err := collectRowsFor(repoDir, ids)
	if err != nil {
		return nil, nil, err
	}
	works, err := collectWorkRowsFor(repoDir, ids)
	return rows, works, err
}

// setTimes records, in a whole build, when the index synced (when known) and
// when it was built.
func setTimes(tx *sql.Tx, syncedAt, rebuiltAt time.Time) error {
	if !syncedAt.IsZero() {
		if _, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('synced_at', ?)`, syncedAt.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('rebuilt_at', ?)`, rebuiltAt.UTC().Format(time.RFC3339))
	return err
}

// cloneHead is the clone's HEAD sha, "" when it cannot be read (a test tree
// that is not a git repo): the index then records no head.
func cloneHead(repoDir string) string {
	h, err := gitback.HeadSHA(repoDir)
	if err != nil {
		return ""
	}
	return h
}

// setHead records the clone head the index now reflects, in the caller's
// transaction (the same one that wrote synced_at), and marks that every
// question, the lessons pages (hasQuestionsSQL) and the delivered cards
// (hasCardsSQL) are indexed up to it.
func setHead(tx *sql.Tx, head string) error {
	if head == "" {
		return nil
	}
	_, err := tx.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES ('indexed_head', ?), ('asked_head', ?), ('lessons_head', ?), ('cards_head', ?)`, head, head, head, head)
	return err
}

// IndexedHead is the clone head the index at dbPath last indexed; ok is false
// when none is recorded (the caller then rebuilds whole). A failed refresh
// leaves it at the old value, so the next one re-covers the gap.
func IndexedHead(dbPath string) (head string, ok bool) {
	db, err := openDB(dbPath)
	if err != nil {
		return "", false
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT value FROM meta WHERE key = 'indexed_head'`).Scan(&head); err != nil {
		return "", false
	}
	return head, head != ""
}

func insertRows(tx *sql.Tx, rows []row) error {
	stmt, err := tx.Prepare(insertSQL)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		if _, err := stmt.Exec(r.entityID, r.kind, r.doc, r.state, r.title, foldIdentifiers(r.body), r.supersededBy, foldIdentifiers(r.questions)); err != nil {
			return err
		}
	}
	return nil
}

// Update re-indexes only the entities in ids: their rows are deleted and
// reinserted from the clone at repoDir, in one transaction; an id the clone no
// longer has is only deleted. It needs an index Rebuild already built (an
// error otherwise: the caller falls back to Rebuild). syncedAt, when not zero,
// replaces the recorded sync time; with zero the recorded time stays, and
// FETCH_HEAD is not consulted (the index never saw that fetch). Only the touched entities' files are read.
func Update(repoDir, dbPath string, ids []string, syncedAt time.Time) error {
	defer telemetry.IndexWork(false)()
	if _, err := os.Stat(dbPath); err != nil {
		return err
	}
	ids = slices.Compact(slices.Sorted(slices.Values(ids))) // an entity named twice would be indexed twice
	head := cloneHead(repoDir)
	rows, workRows, err := collectFor(repoDir, ids)
	if err != nil {
		return err
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	db, err := openDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// An index built before works were indexed has no works_fts: its work rows
	// are skipped, not created half-filled; the search rebuilds it whole.
	var hasWorks int
	if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'works_fts' AND sql LIKE '%raw_title%'`).Scan(&hasWorks); err != nil {
		return err
	}
	if err := checkWhole(tx); err != nil {
		return err
	}
	if err := updateCards(tx, ids, rows); err != nil {
		return err
	}
	// Likewise an index without passages (F-0532) is skipped, not half-created:
	// the freshness check rebuilds it whole.
	var hasPassages int
	if err := tx.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'passages'`).Scan(&hasPassages); err != nil {
		return err
	}
	for id := range want {
		if _, err := tx.Exec(`DELETE FROM docs WHERE entity_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM `+whenTable(id)+` WHERE entity_id = ?`, id); err != nil {
			return err
		}
		if hasPassages > 0 {
			if _, err := tx.Exec(`DELETE FROM passages WHERE entity_id = ?`, id); err != nil {
				return err
			}
		}
		if hasWorks > 0 && strings.HasPrefix(id, "W-") {
			if _, err := tx.Exec(`DELETE FROM works_fts WHERE work_id = ?`, id); err != nil {
				return err
			}
		}
	}
	if err := insertRows(tx, rows); err != nil {
		return err
	}
	if err := insertWhenRows(tx, rows); err != nil {
		return err
	}
	if hasPassages > 0 {
		if err := insertPassages(tx, rows); err != nil {
			return err
		}
	}
	if hasWorks > 0 {
		if err := insertWorkRows(tx, workRows); err != nil {
			return err
		}
	}
	if !syncedAt.IsZero() {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO meta (key, value) VALUES ('synced_at', ?)`, syncedAt.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	if err := setHead(tx, head); err != nil {
		return err
	}
	return tx.Commit()
}

// checkWhole fails on an index an older cerne built, or wrote to since, so the
// caller rebuilds it whole instead of filling it for a few ids (N-0275).
func checkWhole(tx *sql.Tx) error {
	for _, c := range []struct {
		sql  string
		want int
		err  error
	}{
		// Declared triggers (F-0457) and caveats (F-0699).
		{`SELECT count(*) FROM sqlite_master WHERE name IN ('note_when', 'caveat_when')`, 2, errNoWhenTable},
		{hasQuestionsSQL, 1, errNoQuestions},
		{hasExperiencesSQL, 1, errNoExperiences},
		{hasCardsSQL, 1, errNoCards},
	} {
		var has int
		if err := tx.QueryRow(c.sql).Scan(&has); err != nil {
			return err
		}
		if has < c.want {
			return c.err
		}
	}
	return nil
}

// IDsFromPaths maps backend paths (as `git diff --name-only` prints them) to
// the entity ids they belong to: entities/<kind>/<id>.json,
// content/{features,works,worklogs}/<id>/<file> and content/<kind>/<id>.md (errata included).
// Other paths map to nothing; the result is sorted and de-duplicated.
// ponytail: content/<other>/<x>.md (wiki, runs, ...) also yields an id, but one
// with no FTS rows, so for Update it is a delete-only no-op; filter by kind if
// that ever costs.
func IDsFromPaths(paths []string) []string {
	seen := map[string]bool{}
	for _, p := range paths {
		parts := strings.Split(p, "/")
		stem := func(s string) string { return strings.TrimSuffix(s, filepath.Ext(s)) }
		switch {
		case len(parts) == 3 && parts[0] == "entities" && strings.HasSuffix(parts[2], ".json"):
			seen[stem(parts[2])] = true
		case len(parts) == 4 && parts[0] == "content" && (parts[1] == "features" || parts[1] == "works" || parts[1] == "worklogs"):
			seen[parts[2]] = true
		case len(parts) == 3 && parts[0] == "content" && strings.HasSuffix(parts[2], ".md"):
			seen[stem(parts[2])] = true
		case len(parts) == 4 && parts[1] == "wiki" && parts[2] == "lessons":
			seen[LessonsPrefix+stem(parts[3])] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// hasQuestionsSQL is 1 when the index has the questions of every note (F-0742),
// decision and runbook (F-0750): the column, and the mark setHead leaves at the
// head last indexed. An older cerne writing to the same index moves
// indexed_head without the mark (questions_head when it knew the notes' alone)
// and inserts rows without questions, so the two differ until a rebuild. The lessons pages (F-0752) have
// a mark of their own, for a cerne that knows the questions and not them.
const hasQuestionsSQL = `SELECT count(*) FROM pragma_table_info('docs') WHERE name = 'questions'
	AND (SELECT value FROM meta WHERE key = 'indexed_head') IS (SELECT value FROM meta WHERE key = 'asked_head')
	AND (SELECT value FROM meta WHERE key = 'indexed_head') IS (SELECT value FROM meta WHERE key = 'lessons_head')`

// errNoQuestions makes Update fail on an index without them, so the caller
// rebuilds it whole.
var errNoQuestions = errors.New("index lacks questions; rebuild it")

// Search runs an FTS5 MATCH query against the index at dbPath and returns up
// to limit results ordered by bm25 rank. The user string is passed through
// as-is; when fts5 rejects it (special-character syntax error) the query is
// retried quoted as a single phrase.
func Search(dbPath, query string, limit int) ([]Result, error) {
	return searchDocs(dbPath, query, "", limit)
}

// searchDocs is Search over the documents filter (an SQL "AND …" suffix, ""
// for all) admits.
func searchDocs(dbPath, query, filter string, limit int) ([]Result, error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	results, err := runQuery(db, matchOf(query), filter, limit)
	if err != nil {
		// fts5 rejects special characters with assorted messages ("fts5:
		// syntax error", "no such column" for F-0001-style tokens, ...);
		// rather than pattern-match them, retry once with the whole string
		// quoted as a phrase. Non-query errors (missing table, I/O) fail
		// identically on the retry and still surface.
		return runQuery(db, quotePhrase(query), filter, limit)
	}
	return results, nil
}

// ftsSyntax matches a query written in FTS5 syntax: a quoted phrase, a prefix
// star at the end of a word, an uppercase operator, or a column of the index
// followed by a colon. Any other mark is the punctuation of a plain sentence
// (F-0750).
var ftsSyntax = regexp.MustCompile(`"[^"]+"|[\p{L}\p{N}_]\*(?:[\s)]|$)|\b(?:AND|OR|NOT|NEAR)\b` +
	`|(?:^|[\s(-])(?i:entity_id|title|body|questions|\{[a-z_ ]+\})\s*:`)

// notFTS matches a mark FTS5 takes only inside quotes, which quoted removes.
var (
	notFTS = regexp.MustCompile("[?!;/.'`\\\\#@&%$=<>|~\\[\\]]")
	quoted = regexp.MustCompile(`"[^"]*"`)
)

// matchOf is the MATCH expression of query: as written when it is FTS5 syntax,
// else its words without the punctuation around them. A word with a mark inside
// (F-0001, web/dist) is quoted.
func matchOf(query string) string {
	if UsesFTSSyntax(query) {
		return query
	}
	other := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' }
	var words []string
	for _, w := range strings.Fields(query) {
		switch w = strings.TrimFunc(w, other); {
		case w == "":
			continue
		case strings.ContainsFunc(w, other):
			w = quotePhrase(w)
		}
		words = append(words, w)
	}
	if words == nil {
		return quotePhrase(query)
	}
	return strings.Join(words, " ")
}

// UsesFTSSyntax is whether query is written in FTS5 syntax, which the search
// runs as written: the glossary swap leaves it alone (F-0603). With a mark FTS5
// refuses it could never run, so it is a plain sentence.
func UsesFTSSyntax(query string) bool {
	return ftsSyntax.MatchString(query) && !notFTS.MatchString(quoted.ReplaceAllString(query, ""))
}

// SearchBroad is Search, but when no document has all the terms it retries
// with the query's keywords OR-joined (bm25 order) and reports broadened=true.
// It does not retry when the query already uses FTS5 syntax or has fewer than
// two keywords (F-0343).
func SearchBroad(dbPath, query string, limit int) ([]Result, bool, error) {
	return searchBroad(dbPath, query, "", limit)
}

// SearchBroadLive is SearchBroad without the documents of abandoned entities
// (F-0746), but for the entity whose id is the query: its documents come first.
func SearchBroadLive(dbPath, query string, limit int) ([]Result, bool, error) {
	gone := `state IN ('` + strings.Join(domain.AbandonedStates, "', '") + `')`
	var own []Result
	if id := domain.CanonicalID(query); entityID.MatchString(id) {
		var err error
		if own, err = searchDocs(dbPath, query, ` AND entity_id = '`+id+`' AND `+gone, limit); err != nil {
			return nil, false, err
		}
	}
	rest, broadened, err := searchBroad(dbPath, query, ` AND NOT `+gone, limit)
	if err != nil {
		return nil, false, err
	}
	res := append(own, rest...)
	if limit >= 0 && len(res) > limit {
		res = res[:limit]
	}
	return res, broadened, nil
}

// entityID is a query that is nothing but an entity id.
var entityID = regexp.MustCompile(`^[A-Z]{1,2}-\d+$`)

func searchBroad(dbPath, query, filter string, limit int) ([]Result, bool, error) {
	results, err := searchDocs(dbPath, query, filter, limit)
	if err != nil || len(results) > 0 || UsesFTSSyntax(query) || len(keywordTerms(query)) < 2 {
		return results, false, err
	}
	results, err = searchDocs(dbPath, Keywords(query), filter, limit)
	return results, len(results) > 0, err
}

func runQuery(db *sql.DB, query, filter string, limit int) ([]Result, error) {
	rows, err := db.Query(fmt.Sprintf(searchSQL, filter), query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []Result{}
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.EntityID, &r.Kind, &r.Doc, &r.State, &r.Title, &r.Snippet, &r.SupersededBy); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// quotePhrase wraps query as one fts5 phrase string, escaping embedded quotes.
func quotePhrase(query string) string {
	return `"` + strings.ReplaceAll(query, `"`, `""`) + `"`
}

// collectRows loads every entity from the backend and pairs it with its
// content documents.
func collectRows(repoDir string) ([]row, error) {
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	decisions, err := store.LoadAllDecisions(repoDir)
	if err != nil {
		return nil, err
	}
	references, err := store.LoadAllReferences(repoDir)
	if err != nil {
		return nil, err
	}
	runbooks, err := store.LoadAllRunbooks(repoDir)
	if err != nil {
		return nil, err
	}
	notes, err := store.LoadAllNotes(repoDir)
	if err != nil {
		return nil, err
	}
	historicals, err := store.LoadAllHistoricals(repoDir)
	if err != nil {
		return nil, err
	}
	researches, err := store.LoadAllResearch(repoDir)
	if err != nil {
		return nil, err
	}
	caveats, err := store.LoadAllCaveats(repoDir)
	if err != nil {
		return nil, err
	}

	var rows []row
	cardOf := deliveredOf(repoDir)
	parents := map[string]bool{}
	for _, f := range features {
		parents[f.Parent] = true
	}
	for _, f := range features {
		r, err := featureRows(repoDir, f, func() map[string]bool { return parents }, cardOf)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r...)
	}
	for _, d := range decisions {
		r, err := decisionRow(repoDir, d)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	for _, ref := range references {
		r, err := referenceRow(repoDir, ref)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	for _, rb := range runbooks {
		r, err := runbookRow(repoDir, rb)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	for _, n := range notes {
		r, err := noteRow(repoDir, n)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	for _, h := range historicals {
		rows = append(rows, historicalRow(h))
	}
	for _, q := range researches {
		r, err := researchRow(repoDir, q)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	for _, c := range caveats {
		rows = append(rows, caveatRow(c))
	}
	pages, err := filepath.Glob(filepath.Join(repoDir, "content", "wiki", "lessons", "*.md"))
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		r, err := lessonsRows(repoDir, LessonsPrefix+strings.TrimSuffix(filepath.Base(p), ".md"))
		if err != nil {
			return nil, err
		}
		rows = append(rows, r...)
	}
	return rows, nil
}

// LessonsPrefix opens the id of a lessons page (F-0752), before its component.
const LessonsPrefix = "wiki:lessons/"

// lessonsRows is the row of the lessons page id, none when it has no file.
func lessonsRows(repoDir, id string) ([]row, error) {
	body, ok, err := readDoc(filepath.Join(repoDir, "content", "wiki", "lessons", strings.TrimPrefix(id, LessonsPrefix)+".md"))
	if err != nil || !ok {
		return nil, err
	}
	title, rest, _ := strings.Cut(strings.TrimSpace(body), "\n")
	return []row{{entityID: id, kind: "wiki", doc: "doc", state: "current", title: strings.TrimPrefix(title, "# "), body: rest}}, nil
}

// collectRowsFor is collectRows restricted to ids, in the same order: it opens
// only those entities' files (entities/<kind>/<id>.json, their content docs and
// errata), so an incremental Update does not read the whole clone. An id with
// no entity file (removed, or a kind that is not indexed) yields no rows.
func collectRowsFor(repoDir string, ids []string) ([]row, error) {
	sorted := slices.Sorted(slices.Values(ids))
	cardOf := deliveredOf(repoDir)
	var parents map[string]bool
	parentsOf := func() map[string]bool { // read once, and only for a delivered card
		if parents == nil {
			parents = map[string]bool{}
			if all, err := store.LoadAllFeatures(repoDir); err == nil {
				for _, f := range all {
					parents[f.Parent] = true
				}
			}
		}
		return parents
	}
	var rows []row
	// Same kind order as collectRows.
	for _, prefix := range []string{"F", "D", "R", "RB", "N", "H", "Q", "CV"} {
		for _, id := range sorted {
			p, _, _ := strings.Cut(id, "-")
			// E-, T- and B- share the feature store and documents (F-0203).
			if prefix == "F" && domain.IsFeatureID(id) {
				p = "F"
			}
			if p != prefix {
				continue
			}
			var r []row
			var err error
			switch prefix {
			case "F":
				var f store.Feature
				if f, err = store.LoadFeature(repoDir, id); err == nil {
					r, err = featureRows(repoDir, f, parentsOf, cardOf)
				}
			case "D":
				var d store.Decision
				if d, err = store.LoadDecision(repoDir, id); err == nil {
					var x row
					x, err = decisionRow(repoDir, d)
					r = []row{x}
				}
			case "R":
				var d store.Reference
				if d, err = store.LoadReference(repoDir, id); err == nil {
					var x row
					x, err = referenceRow(repoDir, d)
					r = []row{x}
				}
			case "RB":
				var d store.Runbook
				if d, err = store.LoadRunbook(repoDir, id); err == nil {
					var x row
					x, err = runbookRow(repoDir, d)
					r = []row{x}
				}
			case "N":
				var d store.Note
				if d, err = store.LoadNote(repoDir, id); err == nil {
					var x row
					x, err = noteRow(repoDir, d)
					r = []row{x}
				}
			case "H":
				var h store.Historical
				if h, err = store.LoadHistorical(repoDir, id); err == nil {
					r = []row{historicalRow(h)}
				}
			case "Q":
				var q store.Research
				if q, err = store.LoadResearch(repoDir, id); err == nil {
					var x row
					x, err = researchRow(repoDir, q)
					r = []row{x}
				}
			case "CV":
				var c store.Caveat
				if c, err = store.LoadCaveat(repoDir, id); err == nil {
					r = []row{caveatRow(c)}
				}
			}
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			rows = append(rows, r...)
		}
	}
	for _, id := range sorted {
		if strings.HasPrefix(id, LessonsPrefix) {
			r, err := lessonsRows(repoDir, id)
			if err != nil {
				return nil, err
			}
			rows = append(rows, r...)
		}
	}
	return rows, nil
}

func featureRows(repoDir string, f store.Feature, parentsOf func() map[string]bool, cardOf func() func(store.Feature) Card) ([]row, error) {
	var rows []row
	base := row{entityID: f.ID, kind: "feature", state: string(f.State),
		title: f.Title, supersededBy: f.SupersededBy}
	// Index the tags (D-0003) so a search by facet/component finds the feature
	// even when the term never appears in its prose (mirrors decisions/notes).
	tags := strings.Join(append(append([]string{}, f.Facets...), f.Components...), " ")
	if tags != "" {
		base.body = tags // carried when the feature has no content doc yet
	}
	found := false
	paths := make([]string, 0, len(featureDocFilenames)+1)
	for _, filename := range featureDocFilenames {
		paths = append(paths, filepath.Join(repoDir, "content", "features", f.ID, filename))
	}
	paths = append(paths, filepath.Join(repoDir, "content", "errata", f.ID+".md"))
	for _, path := range paths {
		body, exists, err := readDoc(path)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		r := base
		r.doc = strings.TrimSuffix(filepath.Base(path), ".md")
		if r.doc == f.ID {
			r.doc = "errata"
		}
		r.body = strings.TrimSpace(body + " " + tags)
		rows = append(rows, r)
		found = true
	}
	if !found {
		rows = append(rows, base)
	}
	if of := cardOf(); of != nil && (f.State == domain.StateImplemented || f.State == domain.StateDone) {
		card := of(f)
		rows[0].card = &card
		if card.Experience != "" && !parentsOf()[f.ID] { // never of an epic (F-0697)
			r := base
			r.doc, r.body = "experience", card.Experience
			rows = append(rows, r)
		}
	}
	return rows, nil
}

func decisionRow(repoDir string, d store.Decision) (row, error) {
	r := row{entityID: d.ID, kind: "decision", state: string(d.State),
		title: d.Title, supersededBy: d.SupersededBy, questions: strings.Join(d.Questions, "\n")}
	body, exists, err := readDoc(filepath.Join(repoDir, "content", "decisions", d.ID+".md"))
	if err != nil {
		return r, err
	}
	if exists {
		r.doc, r.body = "doc", body
	}
	if tags := strings.Join(append(append([]string{}, d.Facets...), d.Components...), " "); tags != "" {
		r.body = strings.TrimSpace(r.body + " " + tags)
	}
	return r, nil
}

func referenceRow(repoDir string, ref store.Reference) (row, error) {
	r := row{entityID: ref.ID, kind: "reference", state: string(ref.State), title: ref.Title}
	body, exists, err := readDoc(filepath.Join(repoDir, "content", "references", ref.ID+".md"))
	if err != nil {
		return r, err
	}
	if exists {
		r.doc, r.body = "doc", body
	}
	if tags := strings.Join(append(append([]string{}, ref.Facets...), ref.Components...), " "); tags != "" {
		r.body = strings.TrimSpace(r.body + " " + tags)
	}
	return r, nil
}

func runbookRow(repoDir string, rb store.Runbook) (row, error) {
	r := row{entityID: rb.ID, kind: "runbook", state: string(rb.State),
		title: rb.Title, supersededBy: rb.SupersededBy, questions: strings.Join(rb.Questions, "\n")}
	body, exists, err := readDoc(filepath.Join(repoDir, "content", "runbooks", rb.ID+".md"))
	if err != nil {
		return r, err
	}
	if exists {
		r.doc, r.body = "doc", body
	}
	return r, nil
}

func noteRow(repoDir string, n store.Note) (row, error) {
	r := row{entityID: n.ID, kind: "note", state: string(n.State),
		title: n.Title, supersededBy: n.SupersededBy, questions: strings.Join(n.Questions, "\n")}
	if n.State == domain.NoteActive {
		r.when = n.When
	}
	body, exists, err := readDoc(filepath.Join(repoDir, "content", "notes", n.ID+".md"))
	if err != nil {
		return r, err
	}
	if exists {
		r.doc, r.body = "doc", body
	}
	if tags := strings.Join(append(append([]string{}, n.Facets...), n.Components...), " "); tags != "" {
		r.body = strings.TrimSpace(r.body + " " + tags)
	}
	return r, nil
}

// researchRow: a research has no state; its question is the title and its body
// the document and its errata (F-0751) plus the tags, as a note's (F-0548).
func researchRow(repoDir string, q store.Research) (row, error) {
	r := row{entityID: q.ID, kind: "research", title: q.Title}
	body, exists, err := readDoc(filepath.Join(repoDir, "content", "research", q.ID+".md"))
	if err != nil {
		return r, err
	}
	if exists {
		r.doc, r.body = "doc", body
	}
	errata, _, err := readDoc(filepath.Join(repoDir, "content", "errata", q.ID+".md"))
	if err != nil {
		return r, err
	}
	r.body = strings.TrimSpace(r.body + "\n\n" + errata)
	if tags := strings.Join(append(append([]string{}, q.Facets...), q.Components...), " "); tags != "" {
		r.body = strings.TrimSpace(r.body + " " + tags)
	}
	return r, nil
}

// caveatRow: a caveat (F-0699) has no content doc; its gist, body and tags
// are the searchable body, and an active one carries its triggers.
func caveatRow(c store.Caveat) row {
	body := strings.Join(append(append([]string{c.Gist, c.Body}, c.Facets...), c.Components...), " ")
	r := row{entityID: c.ID, kind: "caveat", state: string(c.State), title: c.Title, body: strings.TrimSpace(body)}
	if c.State == domain.CaveatActive {
		r.when = c.When
	}
	return r
}

// historicalRow: historical entities have no content doc; their aliases and
// reason form the searchable body so the index is the door to them.
func historicalRow(h store.Historical) row {
	body := strings.TrimSpace(strings.Join(h.Aliases, " ") + " " + h.Reason)
	return row{entityID: h.ID, kind: "historical", state: string(h.State),
		title: h.Name, body: body, supersededBy: h.SupersededBy}
}

// identifier matches a run of letters/digits that starts with a letter.
var identifier = regexp.MustCompile(`[A-Za-z][A-Za-z0-9]*`)

// foldIdentifiers appends, once per distinct identifier, the parts of every
// camelCase/PascalCase identifier in body ("WorkspaceSwitcher" -> "Workspace
// Switcher", "parseHTTPRequest" -> "parse HTTP Request"), so a search for one
// part finds the document (F-0367). The unicode61 tokenizer keeps such an
// identifier as one token. Letter-digit runs ("F0396") are not split.
func foldIdentifiers(body string) string {
	var parts []string
	seen := map[string]bool{}
	for _, tok := range identifier.FindAllString(body, -1) {
		split := splitCamel(tok)
		if len(split) < 2 || seen[tok] {
			continue
		}
		seen[tok] = true
		parts = append(parts, strings.Join(split, " "))
	}
	if len(parts) == 0 {
		return body
	}
	return body + "\n" + strings.Join(parts, "\n")
}

// splitCamel splits tok before an upper-case letter that follows a lower-case
// letter or a digit ("getV2Client" -> "get", "V2", "Client"), and before the
// last upper of an upper run followed by a lower ("HTTPRequest" -> "HTTP",
// "Request").
func splitCamel(tok string) []string {
	r := []rune(tok)
	isUp := func(c rune) bool { return c >= 'A' && c <= 'Z' }
	isLow := func(c rune) bool { return c >= 'a' && c <= 'z' }
	isDigit := func(c rune) bool { return c >= '0' && c <= '9' }
	var out []string
	start := 0
	for i := 1; i < len(r); i++ {
		if isUp(r[i]) && (isLow(r[i-1]) || isDigit(r[i-1]) || (isUp(r[i-1]) && i+1 < len(r) && isLow(r[i+1]))) {
			out = append(out, string(r[start:i]))
			start = i
		}
	}
	return append(out, string(r[start:]))
}

// readDoc returns the file's searchable text and whether the file exists. The
// leading frontmatter and the HTML comments (the template's guidance lines)
// are not the document: they are neither matched nor quoted (B-0075).
func readDoc(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading %s: %w", path, err)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if _, rest, opens, closed := doccheck.LeadingBlock(lines); opens && closed {
		lines = rest
	}
	return string(doccheck.StripHTMLComments([]byte(strings.Join(lines, "\n")))), true, nil
}

// openDB opens dbPath waiting up to 5 s on a lock held by another writer, so
// two agents writing at once do not turn into a failed refresh (F-0394).
// _txlock=immediate takes the write lock at BEGIN: a deferred read-then-write
// upgrade fails SQLITE_BUSY at once without consulting the busy handler.
func openDB(dbPath string) (*sql.DB, error) {
	return sql.Open("sqlite", dsn(dbPath))
}

// openReadOnly opens an existing index for reading only, with the short busy
// timeout of the hooks: nil, nil when there is no index — it never creates one.
func openReadOnly(dbPath string) (*sql.DB, error) {
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return sql.Open("sqlite", dsnQuery(dbPath, "mode=ro&_pragma=busy_timeout(50)"))
}

// dsn is the sqlite URI for dbPath. A Windows drive path (C:\x\index.db) must
// become file:///C:/x/index.db: url.URL alone would read "C:" as a host.
func dsn(dbPath string) string {
	return dsnQuery(dbPath, "_pragma=busy_timeout(5000)&_txlock=immediate")
}

func dsnQuery(dbPath, query string) string {
	p := dbPath
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') && (p[0]|0x20 >= 'a' && p[0]|0x20 <= 'z') {
		p = "/" + strings.ReplaceAll(p, `\`, "/")
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: query}
	return u.String()
}

// SyncedAt returns when the index at dbPath was last synced with the backend.
// ok is false when the index records no time (built lazily by a first search,
// or built before F-0394); err is only for a real read failure.
func SyncedAt(dbPath string) (t time.Time, ok bool, err error) {
	db, err := openDB(dbPath)
	if err != nil {
		return t, false, err
	}
	defer db.Close()
	var v string
	err = db.QueryRow(`SELECT value FROM meta WHERE key = 'synced_at'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) || (err != nil && strings.Contains(err.Error(), "no such table")) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	t, err = time.Parse(time.RFC3339, v)
	return t, err == nil, err
}
