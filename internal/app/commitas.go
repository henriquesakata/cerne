package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// SyncCommitAs copies git.commit_as from the .cernerc in projDir into the
// backend clone at repoDir, where the gitback commit primitives read it
// (F-0557). Every backend write calls it before committing — the two reconcile
// entries below, and the bootstrap commits of import and of the UI's project
// registration — so a choice changed in the CLI or in the Settings screen
// holds from the next write. Only projDir itself is read, never a project
// above it: no .cernerc there is the cerne identity. An unreadable one fails
// the write instead of guessing whose identity it asked for.
func SyncCommitAs(repoDir, projDir string) error {
	as := gitback.AsCerne
	if projDir != "" {
		if _, err := os.Stat(filepath.Join(projDir, ".cernerc")); err == nil {
			cfg, _, err := project.LoadConfig(projDir)
			if err != nil {
				return err
			}
			as = CommitAs(cfg)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return gitback.SetCommitAs(repoDir, as)
}

// CommitAs is the gitback identity the project's [git] commit_as asks for.
func CommitAs(cfg project.Config) gitback.CommitAs {
	if cfg.Git.AsUser() {
		return gitback.AsUser
	}
	return gitback.AsCerne
}
