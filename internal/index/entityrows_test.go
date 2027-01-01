package index

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func rawIndex(t *testing.T, db string) *sql.DB {
	t.Helper()
	raw, err := sql.Open("sqlite", dsn(db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return raw
}

// column is the first columns of q, joined, sorted.
func column(t *testing.T, raw *sql.DB, q string) []string {
	t.Helper()
	rows, err := raw.Query(q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id, table string
		var row int64
		if err := rows.Scan(&id, &table, &row); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s %s %d", id, table, row))
	}
	slices.Sort(out)
	return out
}

const realRowsSQL = `SELECT entity_id, 'docs', rowid FROM docs UNION ALL
	SELECT entity_id, 'passages', rowid FROM passages UNION ALL SELECT work_id, 'works_fts', rowid FROM works_fts`

// F-0822 crit. 1: the rows of a document leave by their rowid, and the list of
// the documents comes from no text table. FTS5 answers any other column by
// reading its whole table.
func TestNoTextTableIsReadWhole(t *testing.T) {
	_, db := builtIndex(t)
	raw := rawIndex(t, db)
	plan := func(q string, args ...any) string {
		t.Helper()
		rows, err := raw.Query(`EXPLAIN QUERY PLAN `+q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		defer rows.Close()
		var steps []string
		for rows.Next() {
			var id, parent, unused int
			var step string
			if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
				t.Fatal(err)
			}
			steps = append(steps, step)
		}
		return strings.Join(steps, "; ")
	}
	for table := range idColumns {
		q := deleteRowSQL(table)
		args := slices.Repeat([]any{1}, strings.Count(q, "?"))
		if got := plan(q, args...); !strings.HasSuffix(got, "VIRTUAL TABLE INDEX 0:=") {
			t.Errorf("%s\nplan: %s", q, got)
		}
	}
	if got := plan(entitiesSQL); strings.Contains(got, "VIRTUAL TABLE") {
		t.Errorf("%s\nplan: %s", entitiesSQL, got)
	}
}

// F-0822 crit. 1: after any write the index knows where every row of every
// document is, and searches as one built whole.
func TestEntityRowsFollowEveryWrite(t *testing.T) {
	repoDir := seedBackend(t)
	saveNoteBody(t, repoDir, "N-0050", "Longa", words(900, "palavra"))
	saveWorkT(t, repoDir, store.Work{ID: "W-0001", Title: "girafa", State: domain.WorkActive, Actor: "bo"})
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name, id string
		write    func()
	}{
		{"built", "", func() {}},
		{"long note made short", "N-0050", func() { saveNoteBody(t, repoDir, "N-0050", "Curta", "zebra") }},
		{"note made long", "N-0050", func() { saveNoteBody(t, repoDir, "N-0050", "Longa", words(700, "zebra")) }},
		{"note created", "N-0051", func() { saveNoteT(t, repoDir, "N-0051", "zebra nova") }},
		{"work renamed", "W-0001", func() {
			saveWorkT(t, repoDir, store.Work{ID: "W-0001", Title: "zebra", State: domain.WorkDone, Actor: "bo"})
		}},
		{"note removed", "N-0051", func() {
			if err := os.Remove(filepath.Join(repoDir, "entities", "notes", "N-0051.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"note created after a removal", "N-0052", func() { saveNoteT(t, repoDir, "N-0052", "girafa") }},
		{"card edited", "F-0002", func() { writeContent(t, repoDir, "content/features/F-0002/spec.md", "zebra\n") }},
	} {
		step.write()
		store.Forget()
		if step.id != "" {
			if err := Update(repoDir, db, []string{step.id}, time.Time{}); err != nil {
				t.Fatalf("%s: %v", step.name, err)
			}
		}
		raw := rawIndex(t, db)
		real, known := column(t, raw, realRowsSQL), column(t, raw, `SELECT entity_id, tbl, row FROM entity_rows`)
		if !slices.Equal(real, known) {
			t.Errorf("%s: rows %q\nknown %q", step.name, real, known)
		}
		if !SameEntities(repoDir, db) {
			t.Errorf("%s: SameEntities = false", step.name)
		}
		whole := filepath.Join(t.TempDir(), "whole.db")
		if err := Rebuild(repoDir, whole, time.Time{}); err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{"zebra", "girafa", "palavra10"} {
			got, want := append(hits(t, db, q), workIDs(t, db, q)...), append(hits(t, whole, q), workIDs(t, whole, q)...)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q finds %v, built whole %v", step.name, q, got, want)
			}
		}
	}
}

// F-0822 crit. 2: an index an older cerne built or wrote to is refused, so the
// caller builds it whole, and no row of another document leaves it meanwhile.
func TestIndexWithUnknownRowsIsRebuiltOnce(t *testing.T) {
	const move = `INSERT INTO docs (entity_id, title) SELECT entity_id, title FROM docs WHERE entity_id = 'N-0001';
		DELETE FROM docs WHERE rowid = (SELECT min(rowid) FROM docs WHERE entity_id = 'N-0001');`
	for name, c := range map[string]struct {
		age  string
		told bool // the marks alone say it
	}{
		"built before":  {`DROP TABLE entity_rows`, true},
		"written since": {move + `UPDATE meta SET value = 'another' WHERE key IN ('indexed_head', 'asked_head', 'lessons_head', 'cards_head')`, true},
		// It moved the clone away and back: every mark is right again.
		"written since, at the same commit": {move, false},
		"the place of its row is another's": {`UPDATE entity_rows SET row = (SELECT rowid FROM docs WHERE entity_id = 'D-0001') WHERE entity_id = 'N-0001' AND tbl = 'docs'`, false},
	} {
		t.Run(name, func(t *testing.T) {
			repo, db := deliveredBackend(t)
			if err := Rebuild(repo, db, time.Time{}); err != nil || !HasWorks(db) {
				t.Fatalf("a fresh index: %v", err)
			}
			raw := rawIndex(t, db)
			if _, err := raw.Exec(c.age); err != nil {
				t.Fatal(err)
			}
			if c.told && HasWorks(db) {
				t.Error("HasWorks = true: the search would not rebuild it")
			}
			before := column(t, raw, realRowsSQL)
			ids := []string{"N-0001"}
			if c.told { // refused whatever the write touches, or its marks would vouch for the other rows
				ids = []string{"D-0001", "N-0001"}
			}
			for _, id := range ids {
				if err := Update(repo, db, []string{id}, time.Time{}); err == nil {
					t.Errorf("Update of %s accepted it", id)
				}
			}
			if after := column(t, raw, realRowsSQL); !slices.Equal(after, before) {
				t.Errorf("rows %q\nbefore %q", after, before)
			}
			if err := Rebuild(repo, db, time.Time{}); err != nil || !HasWorks(db) {
				t.Errorf("after the rebuild: %v", err)
			}
			if err := Update(repo, db, []string{"N-0001"}, time.Time{}); err != nil {
				t.Errorf("update after the rebuild: %v", err)
			}
		})
	}
}
