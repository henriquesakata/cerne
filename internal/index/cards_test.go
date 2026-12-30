package index

import (
	"database/sql"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

// deliveredBackend is a committed backend with F-0003 delivered, and a hook
// that gives each delivered card one path.
func deliveredBackend(t *testing.T) (repo, db string) {
	t.Helper()
	old := DeliveredCard
	t.Cleanup(func() { DeliveredCard = old })
	DeliveredCard = func(string) func(store.Feature) Card {
		return func(f store.Feature) Card {
			return Card{Paths: []string{"a/" + f.ID + ".go"}, Lesson: true, Precedent: []byte(`{"id":"` + f.ID + `"}`)}
		}
	}
	repo = seedBackend(t)
	f, err := store.LoadFeature(repo, "F-0003")
	if err != nil {
		t.Fatal(err)
	}
	f.State = "done"
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return repo, filepath.Join(t.TempDir(), "index.db")
}

// F-0800 crit. 1: the index keeps every delivered card, and no other.
func TestCardsOfTheDelivered(t *testing.T) {
	repo, db := deliveredBackend(t)
	if cards, ok := Cards(db); ok || cards != nil {
		t.Fatalf("with no index: %v, %v", cards, ok)
	}
	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	cards, ok := Cards(db)
	if c := cards["F-0003"]; !ok || len(cards) != 1 || !c.Lesson || len(c.Paths) != 1 || c.Paths[0] != "a/F-0003.go" {
		t.Fatalf("cards = %+v, %v", cards, ok)
	}
	if got := Precedents(db, []string{"F-0003", "F-0002"}); len(got) != 1 || string(got["F-0003"]) != `{"id":"F-0003"}` {
		t.Fatalf("precedents = %q", got)
	}
}

// F-0800 crit. 2: an index an older cerne built, or wrote to since, does not
// answer, is not filled for a few ids, and is whole after one rebuild.
func TestIndexWithoutCardsIsRebuiltOnce(t *testing.T) {
	for name, age := range map[string]string{
		"built before":  `DROP TABLE delivered`,
		"written since": `UPDATE meta SET value = 'another' WHERE key IN ('indexed_head', 'asked_head', 'lessons_head')`,
	} {
		t.Run(name, func(t *testing.T) {
			repo, db := deliveredBackend(t)
			if err := Rebuild(repo, db, time.Time{}); err != nil || !HasWorks(db) {
				t.Fatalf("a fresh index: %v", err)
			}
			raw, err := sql.Open("sqlite", dsn(db))
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if _, err := raw.Exec(age); err != nil {
				t.Fatal(err)
			}
			if _, ok := Cards(db); ok {
				t.Error("Cards answered from it")
			}
			if HasWorks(db) {
				t.Error("HasWorks = true: the search would not rebuild it")
			}
			if err := Update(repo, db, []string{"F-0003"}, time.Time{}); err == nil {
				t.Error("Update filled it for one card")
			}
			if err := Rebuild(repo, db, time.Time{}); err != nil || !HasWorks(db) {
				t.Errorf("after the rebuild: %v", err)
			}
			if cards, ok := Cards(db); !ok || len(cards) != 1 {
				t.Errorf("after the rebuild: %v, %v", cards, ok)
			}
		})
	}
}
