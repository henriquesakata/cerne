package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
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
			if err := updateIndex(repoDir, db, old, head); err != nil {
				t.Fatal(err)
			}
		})
		// one for the changed paths, one for the old versions of the files
		if n != 2 {
			t.Errorf("%d new cards: %d git processes, want 2", files, n)
		}
	}
}
