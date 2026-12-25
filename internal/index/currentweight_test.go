package index

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedNotes indexes one active note per body: N-0001, N-0002, ...
func seedNotes(t *testing.T, bodies ...string) string {
	t.Helper()
	repo := t.TempDir()
	now := time.Now().UTC()
	if err := os.MkdirAll(filepath.Join(repo, "content", "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, body := range bodies {
		id := fmt.Sprintf("N-%04d", i+1)
		if err := store.SaveNote(repo, store.Note{ID: id, Title: "Nota", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "content", "notes", id+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func current(t *testing.T, db, query string) []string {
	t.Helper()
	rs, err := SearchCurrent(db, query, 20)
	if err != nil {
		t.Fatal(err)
	}
	return entityIDs(rs)
}

// F-0742 crit. 2: terms found in a large part of the documents do not reach
// the floor on their own; with a narrow one they count.
func TestSearchCurrentBroadTermsAlone(t *testing.T) {
	bodies := []string{"cerne zebra"}
	for range 9 {
		bodies = append(bodies, "cerne")
	}
	db := seedNotes(t, bodies...)
	for q, want := range map[string][]string{
		"cerne":              {},
		"cerne yeti":         {},
		"cerne zebra":        {"N-0001"},
		"zebra":              {"N-0001"},
		"zebra ogre elf yak": {}, // the unknown words weigh the most
	} {
		if got := current(t, db, q); !slices.Equal(got, want) {
			t.Errorf("current(%q) = %v, want %v", q, got, want)
		}
	}
}

// F-0742 crit. 2: in a base of few documents no term is broad.
func TestSearchCurrentBroadTermsSmallBase(t *testing.T) {
	db := seedNotes(t, "cerne")
	if got := current(t, db, "cerne"); !slices.Equal(got, []string{"N-0001"}) {
		t.Fatalf("current = %v, want [N-0001]", got)
	}
}
