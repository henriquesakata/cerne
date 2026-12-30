package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// ProjectGit is the [git] block of the .cernerc in projDir itself (F-0557),
// never of a project above it: no .cernerc there, or an empty projDir, is the
// zero block — main and the cerne identity.
func ProjectGit(projDir string) (project.GitConfig, error) {
	if projDir == "" {
		return project.GitConfig{}, nil
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cernerc")); errors.Is(err, os.ErrNotExist) {
		return project.GitConfig{}, nil
	} else if err != nil {
		return project.GitConfig{}, err
	}
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		return project.GitConfig{}, err
	}
	// A hand-edited or merged-in value is checked here too, before any
	// refspec or clone is built from it.
	return cfg.Git, project.CheckBackendBranch(cfg.Git.BackendBranch)
}

// SyncBackend readies the backend clone at repoDir for a write of the project
// at projDir (F-0557): a clone on another branch than git.backend_branch is
// refused (gitback.ErrBranchMismatch), so nothing is published to the old
// branch, and git.commit_as is copied into the clone's config, where the
// gitback commit primitives read it. Every backend write calls it before
// committing — the two reconcile entries below, and the bootstrap commits of
// import and of the UI's project registration — so a choice changed in the
// CLI or in the Settings screen holds from the next write. An unreadable
// .cernerc fails the write instead of guessing. It also takes the clone off a
// queued request's unsent commit (dropOrphan, F-0806).
func SyncBackend(repoDir, projDir string) error {
	g, err := ProjectGit(projDir)
	if err != nil {
		return err
	}
	if err := gitback.CheckBranch(repoDir, g.Branch()); err != nil {
		return err
	}
	if err := gitback.SetCommitAs(repoDir, CommitAs(project.Config{Git: g})); err != nil {
		return err
	}
	return dropOrphan(repoDir)
}

// SyncCommitAndPush is a bootstrap write of the project at projDir (import,
// the UI's project registration): SyncBackend and the commit and push of the
// whole clone run under the backend lock, as the reconcile paths do, so no
// other process changes the clone's identity or branch in between.
func SyncCommitAndPush(repoDir, projDir, msg string) (string, error) {
	var sha string
	err := gitback.WithLock(gitback.LockPath(repoDir), func() error {
		if err := SyncBackend(repoDir, projDir); err != nil {
			return err
		}
		var err error
		sha, err = gitback.CommitAndPush(repoDir, msg)
		return err
	})
	return sha, err
}

// CommitAs is the gitback identity the project's [git] commit_as asks for.
func CommitAs(cfg project.Config) gitback.CommitAs {
	if cfg.Git.AsUser() {
		return gitback.AsUser
	}
	return gitback.AsCerne
}
