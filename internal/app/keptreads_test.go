package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0826 crit. 3: what a command keeps of a clone is read again after it takes a
// lock, with no reset, and after a reset under that same lock, as when a write
// is made again over another commit.
func TestKeptListsFollowTheLockAndTheReset(t *testing.T) {
	repo := t.TempDir()
	aside := func(id string) { // another process
		t.Helper()
		dir := filepath.Join(repo, "entities", "features")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(`{"id":"`+id+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		gitDo(t, repo, "add", ".")
		gitDo(t, repo, "commit", "-qm", id)
	}
	cards := func(when string, want int) {
		t.Helper()
		if all, err := store.LoadAllFeatures(repo); err != nil || len(all) != want {
			t.Fatalf("%s: %d cards, %v, want %d", when, len(all), err, want)
		}
	}
	gitDo(t, repo, "init", "-q")
	aside("F-0001")
	first, err := gitback.HeadSHA(repo)
	if err != nil {
		t.Fatal(err)
	}
	defer store.KeepEvents(gitback.LockCount)()
	defer store.Remember()()
	cards("first read", 1)
	aside("F-0002")
	cards("written aside, no lock yet", 1)
	if err := gitback.WithLock(filepath.Join(t.TempDir(), "repo.lock"), func() error {
		cards("lock taken", 2)
		if err := gitback.ResetHard(repo, first); err != nil {
			return err
		}
		cards("reset under the lock", 1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
