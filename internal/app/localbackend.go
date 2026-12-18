package app

import (
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// LocalBackendWithoutRemote reports the absolute path of the project's backend
// when it is a local git repository with no remote configured, unless
// git.local_backend_ok says it is meant to stay local (F-0643). It reads the
// repository's config only — no network — and fails open: an unreadable
// backend is no warning (N-0021). projDir is the .cernerc directory, which a
// relative backend is relative to.
func LocalBackendWithoutRemote(cfg project.Config, projDir string) (string, bool) {
	if cfg.Git.LocalBackendOK {
		return "", false
	}
	path, ok := gitback.LocalBackendPath(cfg.Backend, projDir)
	if !ok {
		return "", false
	}
	if has, err := gitback.HasRemote(path); err != nil || has {
		return "", false
	}
	return path, true
}
