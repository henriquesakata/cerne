package app

import (
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
)

// indexWholeEvery is how old the last whole build may be before the pull does
// it again: what an update cannot see heals there (F-0805).
const indexWholeEvery = 7 * 24 * time.Hour

// PullIndex leaves the search index at dbPath holding the clone's HEAD, synced
// at now, for cerne pull: it redoes what changed since the indexed commit, and
// builds whole when that cannot give what a whole build would. It runs under
// the backend lock, as RebuildIndex does.
func PullIndex(repoDir, dbPath string, now time.Time) error {
	return gitback.WithLock(gitback.LockPath(repoDir), func() error {
		if updatedOnPull(repoDir, dbPath, now) && index.SameEntities(repoDir, dbPath) {
			return nil
		}
		return index.Rebuild(repoDir, dbPath, now)
	})
}

// updatedOnPull reports whether the index was brought to HEAD by an update;
// false when there is none, its schema is older, its commit is not an ancestor,
// its last whole build is too old or the update failed.
func updatedOnPull(repoDir, dbPath string, now time.Time) bool {
	// HasWorks first: an Update skips in silence a works or passages table the
	// index lacks.
	if !index.HasWorks(dbPath) {
		return false
	}
	at, ok := index.RebuiltAt(dbPath)
	if !ok || at.After(now) || now.Sub(at) > indexWholeEvery {
		return false
	}
	old, ok := index.IndexedHead(dbPath)
	head, err := gitback.HeadSHA(repoDir)
	if !ok || err != nil {
		return false
	}
	if old == head { // nothing to redo: record the sync
		return index.Update(repoDir, dbPath, nil, now) == nil
	}
	if ahead, err := gitback.IsAncestor(repoDir, old, head); err != nil || !ahead {
		return false
	}
	return updateIndex(repoDir, dbPath, old, head) == nil
}
