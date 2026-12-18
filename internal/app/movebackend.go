package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

var (
	// ErrNoLocalBackend: the project's backend is already a remote one.
	ErrNoLocalBackend = errors.New("no local backend to move")
	// ErrBackendUnpublished: the cache clone holds work the backend never got.
	ErrBackendUnpublished = errors.New("the cache clone has unpublished work")
	// ErrDestinationNotEmpty: the destination has a history of its own.
	ErrDestinationNotEmpty = errors.New("the destination repository is not empty")
)

// ErrCredentialsInURL: the destination URL carries a password, which would be
// written into the committed .cernerc.
var ErrCredentialsInURL = errors.New("the backend URL carries a password")

// MoveResult says what a backend move did.
type MoveResult struct {
	OldPath string   // the old backend folder, kept intact
	URL     string   // the new backend, credentials dropped
	Files   []string // files of the project repository to commit
}

// MoveBackend moves the local backend of the project found from startDir to
// the empty git repository at url (F-0643): it pushes every branch and tag,
// then points the cache clone, the .cernerc and the docs.lock at url. Every
// check runs before the first write, nothing is forced, and the old backend
// is never touched. Each write can be redone, so running it again with the
// same url finishes an interrupted move.
func MoveBackend(startDir, url string) (MoveResult, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return MoveResult{}, errors.New("backend move needs the url of an empty git repository")
	}
	shown := gitback.RedactURL(url)
	if _, rest, ok := strings.Cut(url, "://"); ok {
		auth, _, _ := strings.Cut(rest, "/")
		if info, _, hasAt := strings.Cut(auth, "@"); hasAt && strings.Contains(info, ":") {
			return MoveResult{}, fmt.Errorf("%w (%s): the URL goes into the committed .cernerc; use an SSH URL or an https URL without the password and let a git credential helper (or CERNE_GIT_TOKEN) supply it", ErrCredentialsInURL, shown)
		}
	}
	cfg, projDir, err := project.LoadConfig(startDir)
	if err != nil {
		return MoveResult{}, err
	}
	// The writes run in order, so an interrupted run leaves some of them done:
	// when the .cernerc already names url, the docs.lock still names the old one.
	lock, lockErr := project.LoadLock(projDir)
	if lockErr != nil && !errors.Is(lockErr, project.ErrNoLock) {
		return MoveResult{}, lockErr
	}
	current := cfg.Backend
	if gitback.SameBackend(current, url) && lockErr == nil && !gitback.SameBackend(lock.Backend, url) {
		current = lock.Backend
	}
	old, ok := gitback.LocalBackendPath(current, projDir)
	if !ok || gitback.SameBackend(old, url) {
		return MoveResult{}, fmt.Errorf("%w: the backend of this project is already %s", ErrNoLocalBackend, gitback.RedactURL(current))
	}
	branch := cfg.Git.Branch()
	headRef := "refs/heads/" + branch
	local, err := gitback.LocalRefs(old)
	if err != nil {
		return MoveResult{}, fmt.Errorf("reading the local backend %s: %w", old, err)
	}
	if local[headRef] == "" {
		return MoveResult{}, fmt.Errorf("the local backend %s has no %s branch: nothing to move", old, branch)
	}

	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return MoveResult{}, err
	}
	repoDir := filepath.Join(cacheDir, "repo")
	_, statErr := os.Stat(filepath.Join(repoDir, ".git"))
	hasClone := statErr == nil
	var res MoveResult
	run := func() error {
		// Read again under the lock: a push may have landed since the first read.
		var err error
		if local, err = gitback.LocalRefs(old); err != nil {
			return fmt.Errorf("reading the local backend %s: %w", old, err)
		}
		if hasClone {
			if err := checkCloneReady(repoDir, old, url, branch, local[headRef]); err != nil {
				return err
			}
		}
		if err := checkDestination(old, url, shown, local); err != nil {
			return err
		}

		if err := gitback.PushAllTo(old, url); err != nil {
			return fmt.Errorf("pushing the backend to %s: %w", shown, err)
		}
		if got, err := gitback.RemoteRefs(url); err != nil || got[headRef] != local[headRef] {
			return fmt.Errorf("after the push, %s has %s at %q, want %q (err: %v): the project was not switched; run the command again", shown, headRef, got[headRef], local[headRef], err)
		}
		if hasClone {
			if err := gitback.SetOriginURL(repoDir, url); err != nil {
				return err
			}
		}
		if err := project.SetBackend(projDir, url); err != nil {
			return err
		}
		if lockErr == nil {
			lock.Backend = url
			if err := project.SaveLock(projDir, lock); err != nil {
				return err
			}
		}
		res = MoveResult{OldPath: old, URL: shown, Files: []string{".cernerc", "docs.lock"}}
		return nil
	}
	if !hasClone {
		if err := run(); err != nil {
			return MoveResult{}, err
		}
		return res, nil
	}
	// The lock cerne push and sync take on the shared clone: a push that lands
	// on the old backend between the unpublished-work check and the origin
	// switch would be left behind.
	if err := gitback.WithLock(gitback.LockPath(repoDir), run); err != nil {
		return MoveResult{}, err
	}
	return res, nil
}

// checkCloneReady refuses a cache clone that is another backend's, or that
// holds a commit or a change the local backend has not received: the move
// would leave them behind.
func checkCloneReady(repoDir, old, url, branch, backendHead string) error {
	if err := gitback.CheckOrigin(repoDir, old); err != nil {
		if gitback.CheckOrigin(repoDir, url) != nil {
			return err
		}
	}
	if err := gitback.CheckBranch(repoDir, branch); err != nil {
		return err
	}
	changes, err := gitback.WorktreeChanges(repoDir)
	if err != nil {
		return err
	}
	unpublished := fmt.Errorf("%w: run 'cerne push' first, then move the backend", ErrBackendUnpublished)
	if len(changes) > 0 {
		return unpublished
	}
	head, err := gitback.HeadSHA(repoDir)
	if errors.Is(err, gitback.ErrNoCommits) || head == backendHead {
		return nil
	}
	if err != nil {
		return err
	}
	// Behind the backend is fine (the next pull catches up); ahead is not.
	if ok, err := gitback.IsAncestor(old, head, backendHead); err != nil || !ok {
		return unpublished
	}
	return nil
}

// checkDestination accepts an empty repository, or one whose refs all sit in
// the local backend's history (a move that was interrupted after the push).
func checkDestination(old, url, shown string, local map[string]string) error {
	refs, err := gitback.RemoteRefs(url)
	if err != nil {
		return fmt.Errorf("reading %s: %w", shown, err)
	}
	for ref, sha := range refs {
		if !(strings.HasPrefix(ref, "refs/heads/") || strings.HasPrefix(ref, "refs/tags/")) || strings.HasSuffix(ref, "^{}") {
			continue
		}
		if local[ref] == sha {
			continue
		}
		if strings.HasPrefix(ref, "refs/heads/") && local[ref] != "" {
			if ok, _ := gitback.IsAncestor(old, sha, local[ref]); ok {
				continue
			}
		}
		return fmt.Errorf("%w: %s has %s, which is not in the history of the local backend; create a new empty repository (no README, no license) and run the command again", ErrDestinationNotEmpty, shown, ref)
	}
	return nil
}
