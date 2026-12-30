package index

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0697 crit. 6: an index built before experiences existed has no marker: it
// is not a complete index (the callers rebuild it once) and cannot be updated
// in place; a Rebuild marks it.
func TestIndexWithoutExperiencesIsRebuilt(t *testing.T) {
	repoDir, db := builtIndex(t)
	if !HasWorks(db) {
		t.Fatal("a fresh index is complete")
	}
	h, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Exec(`DELETE FROM meta WHERE key = 'experiences'`); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if HasWorks(db) {
		t.Error("an index with no experience marker must be rebuilt")
	}
	if err := Update(repoDir, db, []string{"F-0001"}, time.Time{}); err == nil {
		t.Error("Update must refuse an index with no experience marker")
	}
	if err := Rebuild(repoDir, db, time.Time{}); err != nil || !HasWorks(db) {
		t.Errorf("Rebuild marks the index: %v", err)
	}
}

// F-0720 crit. 13: an index built by the version before the learnings carries
// the old mark: it is rebuilt once, and never updated in place.
func TestIndexWithOldExperienceMarkIsRebuiltOnce(t *testing.T) {
	repoDir, db := builtIndex(t)
	h, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Exec(`UPDATE meta SET value = '1' WHERE key = 'experiences'`); err != nil {
		t.Fatal(err)
	}
	h.Close()
	if HasWorks(db) {
		t.Error("an index with the old mark must be rebuilt")
	}
	if err := Update(repoDir, db, []string{"F-0001"}, time.Time{}); err == nil {
		t.Error("Update must refuse an index with the old mark")
	}
	if err := Rebuild(repoDir, db, time.Time{}); err != nil || !HasWorks(db) {
		t.Fatalf("Rebuild marks the index: %v", err)
	}
	if err := Update(repoDir, db, []string{"F-0001"}, time.Time{}); err != nil {
		t.Errorf("a rebuilt index updates in place: %v", err)
	}
}

// F-0697 crit. 6: ExperienceIDs lists the cards with an experience document,
// all of them or those a term matches.
func TestExperienceIDs(t *testing.T) {
	repoDir := seedBackend(t)
	old := DeliveredCard
	t.Cleanup(func() { DeliveredCard = old })
	DeliveredCard = func(string) func(store.Feature) Card {
		return func(f store.Feature) Card { return Card{Experience: "experience of " + f.ID + " zeta"} }
	}
	for _, id := range []string{"F-0002", "F-0003"} { // a candidate is not delivered: promote one
		f, _ := store.LoadFeature(repoDir, id)
		f.State = "done"
		store.SaveFeature(repoDir, f)
	}
	db := t.TempDir() + "/i.db"
	if err := Rebuild(repoDir, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	all, err := ExperienceIDs(db, "")
	if err != nil || len(all) != 2 {
		t.Fatalf("all = %v, %v", all, err)
	}
	one, err := ExperienceIDs(db, "F-0003")
	if err != nil || len(one) != 1 || one[0] != "F-0003" {
		t.Fatalf("matching = %v, %v", one, err)
	}
}

// F-0697 crit. 4: the text filter is applied inside the query, so a term many
// other documents carry cannot crowd the experiences out of a capped result.
func TestExperienceIDsNotCrowdedOut(t *testing.T) {
	repoDir, db := builtIndex(t)
	h, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	tx, _ := h.Begin()
	for i := 0; i < 5200; i++ {
		if _, err := tx.Exec(`INSERT INTO docs (entity_id, kind, doc, state, title, body, superseded_by) VALUES (?, 'feature', 'spec', 'done', 't', 'crowdword crowdword crowdword crowdword', '')`, fmt.Sprintf("F-9%04d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(`INSERT INTO docs (entity_id, kind, doc, state, title, body, superseded_by) VALUES ('F-0003', 'feature', 'experience', 'done', 't', 'a long experience text where crowdword shows once among many many other words to rank last', '')`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	_ = repoDir
	ids, err := ExperienceIDs(db, "crowdword")
	if err != nil || len(ids) != 1 || ids[0] != "F-0003" {
		t.Fatalf("ids = %v, %v", ids, err)
	}
}
