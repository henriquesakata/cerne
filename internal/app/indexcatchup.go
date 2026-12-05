package app

import (
	"os"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
)

// CatchUpIndex brings the search index up to the clone's HEAD after a refresh
// moved the clone (F-0575): a fetched teammate change is a backend change the
// index never saw, and refreshIndex only ran after this machine's own writes.
// Callers are the points that move the clone — the read refresh, the ui pull
// loop and the session-start refresh. Same failure contract as refreshIndex:
// the index is derived, so nothing is returned. No index yet is left alone —
// search and ask build it whole on first use — and an index already at HEAD is
// not touched.
func CatchUpIndex(repoDir string) {
	dbPath := project.IndexPathForRepo(repoDir)
	if _, err := os.Stat(dbPath); err != nil {
		return
	}
	head, err := gitback.HeadSHA(repoDir)
	if err != nil {
		return
	}
	if old, ok := index.IndexedHead(dbPath); ok && old == head {
		return
	}
	refreshIndex(repoDir, head)
}
