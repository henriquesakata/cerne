package index

import (
	"context"
	"database/sql"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedQuestions indexes a note asked about in two languages, in words its
// title and body do not have, and a note about something else.
func seedQuestions(t *testing.T) (repo, db string) {
	t.Helper()
	repo = t.TempDir()
	now := time.Now().UTC()
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "Binário obsoleto", State: domain.NoteActive,
			Questions: []string{"por que rodou a versão velha?", "why did an outdated build run?"}},
		{ID: "N-0002", Title: "Moeda", State: domain.NoteActive},
	} {
		n.CreatedAt, n.UpdatedAt = now, now
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	db = filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repo, db
}

// F-0742 crit. 6: the search finds a note by the questions it answers.
func TestSearchByQuestion(t *testing.T) {
	_, db := seedQuestions(t)
	for _, q := range []string{"versão velha", "outdated build"} {
		rs, _, err := SearchEntities(db, q, 5)
		if err != nil || !slices.Equal(entityIDs(rs), []string{"N-0001"}) {
			t.Errorf("SearchEntities(%q) = %v, %v", q, entityIDs(rs), err)
		}
		if got := current(t, db, q); !slices.Equal(got, []string{"N-0001"}) {
			t.Errorf("SearchCurrent(%q) = %v", q, got)
		}
	}
	// With words the note lacks, the coverage ranking still counts the ones in
	// its questions, as it counts the title's.
	if got := current(t, db, "outdated build yesterday"); !slices.Equal(got, []string{"N-0001"}) {
		t.Errorf("partial = %v", got)
	}
}

// F-0742 crit. 6: ask, the context ring and the cited paths read title and
// body alone, as before.
func TestQuestionsStayOutOfAskAndContext(t *testing.T) {
	_, db := seedQuestions(t)
	if rs, err := RankEntities(db, "outdated build", 5); err != nil || len(rs) != 0 {
		t.Errorf("RankEntities = %v, %v", entityIDs(rs), err)
	}
	// A question with no keyword left is matched as written.
	if rs, err := RankEntities(db, "why an", 5); err != nil || len(rs) != 0 {
		t.Errorf("RankEntities of no keyword = %v, %v", entityIDs(rs), err)
	}
	if ids, err := RankActiveNotes(db, "outdated build", 5); err != nil || len(ids) != 0 {
		t.Errorf("RankActiveNotes = %v, %v", ids, err)
	}
	if hits, err := PhraseNotes(context.Background(), db, []string{"outdated build"}); err != nil || len(hits) != 0 {
		t.Errorf("PhraseNotes = %v, %v", hits, err)
	}
}

// F-0742 crit. 7: an index of the previous schema is rebuilt whole, never
// filled for a few ids, and until then the context ring still reads it.
func TestIndexWithoutQuestions(t *testing.T) {
	repo, db := seedQuestions(t)
	raw, err := sql.Open("sqlite", dsn(db))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, q := range []string{
		`DROP TABLE docs`,
		`CREATE VIRTUAL TABLE docs USING fts5(entity_id, kind UNINDEXED, doc UNINDEXED, state UNINDEXED,
			title, body, superseded_by UNINDEXED)`,
		`INSERT INTO docs VALUES ('N-0002', 'note', 'doc', 'active', 'Moeda', 'moeda', '')`,
	} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if HasWorks(db) {
		t.Error("HasWorks = true without the questions column")
	}
	if err := Update(repo, db, []string{"N-0001"}, time.Time{}); err == nil {
		t.Error("Update of an old index must fail")
	}
	var n int
	if err := raw.QueryRow(`SELECT count(*) FROM docs`).Scan(&n); err != nil || n != 1 {
		t.Errorf("rows = %d, %v; want the old one alone", n, err)
	}
	if ids, err := RankActiveNotes(db, "moeda", 5); err != nil || !slices.Equal(ids, []string{"N-0002"}) {
		t.Errorf("RankActiveNotes on the old index = %v, %v", ids, err)
	}
	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if !HasWorks(db) {
		t.Error("HasWorks = false after Rebuild")
	}
}

// F-0742 crit. 7: a row an older cerne inserted has no questions (NULL): the
// search still reads it, even before the index is rebuilt.
func TestSearchReadsRowsWithoutQuestions(t *testing.T) {
	_, db := seedQuestions(t)
	raw, err := sql.Open("sqlite", dsn(db))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`INSERT INTO docs (entity_id, kind, doc, state, title, body, superseded_by)
		VALUES ('N-0003', 'note', 'doc', 'active', 'Gadget', 'gadget', '')`); err != nil {
		t.Fatal(err)
	}
	if rs, _, err := SearchEntities(db, "gadget", 5); err != nil || !slices.Equal(entityIDs(rs), []string{"N-0003"}) {
		t.Errorf("SearchEntities = %v, %v", entityIDs(rs), err)
	}
	if got := current(t, db, "gadget"); !slices.Equal(got, []string{"N-0003"}) {
		t.Errorf("SearchCurrent = %v", got)
	}
}

// F-0750 crit. 10: an index marked by a cerne that knew the questions of the
// notes alone is rebuilt whole, once.
func TestIndexWithNoteQuestionsAloneIsRebuiltOnce(t *testing.T) {
	repo, _ := seedQuestions(t)
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Time{}); err != nil || !HasWorks(db) {
		t.Fatalf("a fresh index: %v", err)
	}
	raw, err := sql.Open("sqlite", dsn(db))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE meta SET key = 'questions_head' WHERE key = 'asked_head'`); err != nil {
		t.Fatal(err)
	}
	if HasWorks(db) {
		t.Error("HasWorks = true with the mark of the notes alone")
	}
	if err := Update(repo, db, []string{"N-0001"}, time.Time{}); err == nil {
		t.Error("Update filled an old index")
	}
	if err := Rebuild(repo, db, time.Time{}); err != nil || !HasWorks(db) {
		t.Errorf("after the rebuild: %v", err)
	}
}
