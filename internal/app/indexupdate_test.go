package app

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// gitProcesses counts the git processes run while fn runs, not the ones git
// itself starts.
func gitProcesses(t *testing.T, fn func()) int {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_TRACE2_EVENT", dir)
	fn()
	t.Setenv("GIT_TRACE2_EVENT", "0")
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		_, sid, _ := bytes.Cut(data, []byte(`"sid":"`))
		sid, _, _ = bytes.Cut(sid, []byte(`"`))
		if !bytes.Contains(sid, []byte("/")) {
			n++
		}
	}
	return n
}

// F-0805 crit. 15: the index update after a write runs the same number of git
// processes for one changed file and for many.
func TestUpdateIndexRunsFixedGitProcesses(t *testing.T) {
	_, repoDir, _, _ := remintFixture(t)
	db := filepath.Join(t.TempDir(), "index.db")
	for _, files := range []int{1, 20} {
		commitBackend(t, repoDir)
		if err := index.Rebuild(repoDir, db, time.Now()); err != nil {
			t.Fatal(err)
		}
		old, err := gitback.HeadSHA(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		for i := range files {
			id := fmt.Sprintf("F-%04d", 100+i)
			seedFeatureWithSpec(t, repoDir, id, "m", "", "")
			note := store.Note{ID: fmt.Sprintf("N-%04d", 100+i), Title: fmt.Sprintf("nota %d de %d", i, files), State: domain.NoteActive, Informs: []string{id}, CreatedAt: now, UpdatedAt: now}
			if err := store.SaveNote(repoDir, note); err != nil {
				t.Fatal(err)
			}
			if err := store.AppendEvent(repoDir, domain.NewEvent(id, "feature.created", nil, "t")); err != nil {
				t.Fatal(err)
			}
		}
		commitBackend(t, repoDir)
		head, err := gitback.HeadSHA(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		n := gitProcesses(t, func() {
			if _, err := updateIndex(repoDir, db, old, head); err != nil {
				t.Fatal(err)
			}
		})
		// one for the changed paths, one for the old versions of the files
		if n != 2 {
			t.Errorf("%d new cards: %d git processes, want 2", files, n)
		}
	}
}

// indexDump is every row of every table of the index at db, sorted, without the
// two clock readings.
func indexDump(t *testing.T, db string) []string {
	t.Helper()
	conn, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var out []string
	for _, q := range []string{
		"SELECT * FROM docs", "SELECT * FROM passages", "SELECT * FROM works_fts",
		"SELECT * FROM note_when", "SELECT * FROM caveat_when", "SELECT * FROM delivered",
		"SELECT * FROM similar_cards", "SELECT * FROM similar_words",
		"SELECT * FROM meta WHERE key NOT IN ('synced_at', 'rebuilt_at', 'sentinel')",
	} {
		rows, err := conn.Query(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%s %q", q, vals))
		}
		rows.Close()
	}
	slices.Sort(out)
	return out
}

// sameAsRebuilt fails unless the index at db holds what a whole build of
// repoDir holds, table by table.
func sameAsRebuilt(t *testing.T, repoDir, db, step string) {
	t.Helper()
	whole := filepath.Join(t.TempDir(), "whole.db")
	if err := index.Rebuild(repoDir, whole, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, want := indexDump(t, db), indexDump(t, whole)
	only := func(a, b []string) (s []string) {
		for _, row := range a {
			if _, ok := slices.BinarySearch(b, row); !ok {
				s = append(s, row)
			}
		}
		return s
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: updated only:\n%s\nrebuilt only:\n%s", step, strings.Join(only(got, want), "\n"), strings.Join(only(want, got), "\n"))
	}
}

func saveNoteInforming(t *testing.T, repoDir, id, title string, state domain.NoteState, informs ...string) {
	t.Helper()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	n := store.Note{ID: id, Title: title, State: state, Informs: informs, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveNote(repoDir, n); err != nil {
		t.Fatal(err)
	}
}

// F-0805 crit. 13: a delivered card's experience holds the titles of the notes
// that inform it, so a note created, renamed, retired or pointed elsewhere
// redoes the cards it informs, before and after.
func TestUpdateIndexRedoesTheCardsANoteInforms(t *testing.T) {
	_, repoDir, _, _ := remintFixture(t)
	seedFeatureInState(t, repoDir, "F-0002", domain.StateImplemented, "spec.md", "result.md")
	seedFeatureInState(t, repoDir, "F-0003", domain.StateImplemented, "spec.md", "result.md")
	commitBackend(t, repoDir)
	db := filepath.Join(t.TempDir(), "index.db")
	if err := index.Rebuild(repoDir, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name, title string
		state       domain.NoteState
		informs     []string
	}{
		{"note created", "primeira", domain.NoteActive, []string{"F-0002"}},
		{"note renamed", "segunda", domain.NoteActive, []string{"F-0002"}},
		{"note informs another card", "segunda", domain.NoteActive, []string{"F-0003"}},
		{"note retired", "segunda", domain.NoteSuperseded, []string{"F-0003"}},
		{"note back", "segunda", domain.NoteActive, []string{"F-0003"}},
		{"note removed", "", "", nil},
	} {
		old, err := gitback.HeadSHA(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		if step.state == "" {
			if err := os.Remove(filepath.Join(repoDir, "entities", "notes", "N-0001.json")); err != nil {
				t.Fatal(err)
			}
		} else {
			saveNoteInforming(t, repoDir, "N-0001", step.title, step.state, step.informs...)
		}
		commitBackend(t, repoDir)
		head, err := gitback.HeadSHA(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := updateIndex(repoDir, db, old, head); err != nil {
			t.Fatal(err)
		}
		sameAsRebuilt(t, repoDir, db, step.name)
	}
}
