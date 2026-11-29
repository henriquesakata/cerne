package index

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"
)

func words(n int, prefix string) string {
	w := make([]string, n)
	for i := range w {
		w[i] = fmt.Sprintf("%s%d", prefix, i)
	}
	return strings.Join(w, " ")
}

type passageRow struct {
	pos, split int
	body       string
}

func passageRows(t *testing.T, dbPath, id string) []passageRow {
	t.Helper()
	db, err := openDB(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT pos, split, body FROM passages WHERE entity_id = ? ORDER BY CAST(pos AS INTEGER)`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []passageRow
	for rows.Next() {
		var p passageRow
		if err := rows.Scan(&p.pos, &p.split, &p.body); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func saveNoteBody(t *testing.T, repoDir, id, title, body string) {
	t.Helper()
	saveNoteT(t, repoDir, id, title)
	writeContent(t, repoDir, "content/notes/"+id+".md", "---\ncerne_id: "+id+"\n---\n\n"+body+"\n")
}

// F-0532 crit. 1
func TestPassagesLongDocumentIsWindowed(t *testing.T) {
	repoDir := seedBackend(t)
	saveNoteBody(t, repoDir, "N-0050", "Long", words(1000, "w"))
	db := t.TempDir() + "/index.db"
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	got := passageRows(t, db, "N-0050")
	var pos []int
	for _, p := range got {
		pos = append(pos, p.pos)
		if p.split != 1 {
			t.Errorf("window at %d: split = %d, want 1", p.pos, p.split)
		}
	}
	if fmt.Sprint(pos) != "[0 250 500 750]" {
		t.Fatalf("positions = %v, want [0 250 500 750]", pos)
	}
	if n := len(strings.Fields(got[0].body)); n != 300 {
		t.Errorf("first window has %d words, want 300", n)
	}
}

// F-0532 crit. 1
func TestPassagesShortDocumentIsOneUnit(t *testing.T) {
	repoDir := seedBackend(t)
	saveNoteBody(t, repoDir, "N-0051", "Short", words(300, "s"))
	db := t.TempDir() + "/index.db"
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	got := passageRows(t, db, "N-0051")
	if len(got) != 1 || got[0].split != 0 || got[0].pos != 0 || len(strings.Fields(got[0].body)) != 300 {
		t.Fatalf("units = %+v", got)
	}
}

func dropPassages(t *testing.T, dbPath string) {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP TABLE passages`); err != nil {
		t.Fatal(err)
	}
}

// N-0079: an index of the previous schema is rebuilt once.
func TestHasWorksNeedsPassages(t *testing.T) {
	_, db := rebuild(t)
	if !HasWorks(db) {
		t.Fatal("fresh index must pass the freshness check")
	}
	dropPassages(t, db)
	if HasWorks(db) {
		t.Fatal("an index without passages must fail the freshness check")
	}
}

func TestUpdateReplacesOnlyItsPassages(t *testing.T) {
	repoDir := seedBackend(t)
	saveNoteBody(t, repoDir, "N-0052", "A", words(500, "a"))
	saveNoteBody(t, repoDir, "N-0053", "B", words(500, "b"))
	db := t.TempDir() + "/index.db"
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	before := len(passageRows(t, db, "N-0053"))
	saveNoteBody(t, repoDir, "N-0052", "A", words(100, "z"))
	if err := Update(repoDir, db, []string{"N-0052"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	a := passageRows(t, db, "N-0052")
	if len(a) != 1 || !strings.HasPrefix(a[0].body, "z0") {
		t.Fatalf("updated entity units = %+v", a)
	}
	if got := len(passageRows(t, db, "N-0053")); got != before {
		t.Fatalf("untouched entity units %d -> %d", before, got)
	}
}

func TestUpdateDoesNotCreatePassages(t *testing.T) {
	repoDir, db := builtIndex(t)
	dropPassages(t, db)
	saveNoteT(t, repoDir, "N-0054", "x")
	if err := Update(repoDir, db, []string{"N-0054"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if HasWorks(db) {
		t.Fatal("Update must not create the passages table")
	}
}
