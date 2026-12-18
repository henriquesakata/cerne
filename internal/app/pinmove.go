package app

import (
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// PinAdvances reports whether docs.lock should move from pinned to head
// (F-0645): false when they are equal or when every path that differs between
// the two backend trees is operational; true otherwise. Fail-safe: an empty
// pinned, a commit missing from the clone or a failing diff answer true.
// It reads immutable objects by SHA only, never the clone's worktree or HEAD.
func PinAdvances(repoDir, pinned, head string) bool {
	if pinned == head && pinned != "" {
		return false
	}
	paths, err := gitback.ChangedPaths(repoDir, pinned, head)
	if err != nil {
		return true
	}
	for _, p := range paths {
		if !store.IsOperationalPath(p) {
			return true
		}
	}
	return false
}
