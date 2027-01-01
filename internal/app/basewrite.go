package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// The one write to a linked base (F-0767). It has a clone of its own, beside
// the read generations of the same copy:
//
//	<cache>/linked/<sum>/write/repo
//
// It never touches the project: no docs.lock, no .docs/, no branch.

// ErrBaseWrite: a linked base did not take a write: no permission, a hook of
// its server, no network. Nothing changed in the project.
var ErrBaseWrite = errors.New("the base did not take the write")

// writeBase runs mutate on the tip of lb's server and publishes what it wrote,
// by the same mint-publish-remint loop a project's own write uses
// (remintLocked): mutate may run more than once, each time on a newer tip, and
// returns the commit message. A mutate that writes nothing publishes nothing.
// Only the server counts: a commit a crash left in the clone is discarded.
func writeBase(projDir string, lb project.LinkedBase, mutate func(repoDir string) (string, error)) error {
	projDir = projectRoot(projDir)
	dir, err := baseDir(projDir, lb)
	if err != nil {
		return err
	}
	repo := filepath.Join(dir, "write", "repo")
	if err := os.MkdirAll(filepath.Dir(repo), 0o755); err != nil {
		return err
	}
	url := lb.Backend
	if p, ok := gitback.LocalBackendPath(url, projDir); ok {
		url = p
	}
	// mutateErr keeps a refusal of mutate as it is, apart from the failures of
	// the base itself.
	var mutateErr error
	lock := gitback.LockPath(repo)
	err = gitback.WithLock(lock, func() error {
		// A first clone may last longer than the age at which a lock is stolen.
		stop := make(chan struct{})
		defer close(stop)
		go gitback.KeepFresh(lock, baseHeartbeat, stop)
		tip, err := tipOfBase(repo, url, lb.Branch)
		if err != nil {
			return err
		}
		g, err := ProjectGit(projDir)
		if err != nil {
			return err
		}
		if err := gitback.SetCommitAs(repo, CommitAs(project.Config{Git: g})); err != nil {
			return err
		}
		_, conflicts, _, err := remintLocked(nil, repo, tip, "", nil, func() (string, error) {
			msg, err := mutate(repo)
			mutateErr = err
			return msg, err
		}, false, ErrIDRaceLost)
		if err == nil && len(conflicts) > 0 {
			err = &ConflictError{Conflicts: conflicts}
		}
		return err
	})
	switch {
	case mutateErr != nil:
		return mutateErr
	case err != nil:
		return fmt.Errorf("%w %s (no permission to write there, or its server refused it), nothing changed in this project: %w",
			ErrBaseWrite, lb.Name, oneLineErr{err})
	}
	_ = RefreshBase(projDir, lb) // the write stands without it
	return nil
}

// tipOfBase puts the write clone at repo on the branch of the link, at the
// server's tip, and returns it. The clone is disposable: when it cannot be put
// there, it is removed and cloned once more.
func tipOfBase(repo, url, branch string) (string, error) {
	refs, err := gitback.RemoteRefs(url)
	if err != nil {
		return "", err
	}
	tip := refs["refs/heads/"+branch]
	if tip == "" {
		return "", fmt.Errorf("%w: no branch %s there", errNotABackend, branch)
	}
	if exists(repo) && checkoutTip(repo, url, branch, tip) == nil {
		return tip, nil
	}
	if err := os.RemoveAll(repo); err != nil {
		return "", err
	}
	if err := gitback.CloneBranch(url, repo, branch); err != nil {
		return "", err
	}
	return tip, checkoutTip(repo, url, branch, tip)
}

func checkoutTip(repo, url, branch, tip string) error {
	if err := gitback.SetOriginURL(repo, url); err != nil {
		return err
	}
	if err := gitback.CheckBranch(repo, branch); err != nil {
		return err
	}
	if err := gitback.Fetch(repo); err != nil {
		return err
	}
	if err := gitback.ResetHard(repo, tip); err != nil {
		return err
	}
	if !exists(filepath.Join(repo, "project.json")) {
		return fmt.Errorf("%w: branch %s holds no project.json", errNotABackend, branch)
	}
	return nil
}

// oneLineErr is an error of a base's server in one line: what it printed comes
// from outside the project.
type oneLineErr struct{ err error }

func (e oneLineErr) Error() string { return plainLine(e.err.Error()) }

func (e oneLineErr) Unwrap() error { return e.err }
