// Package gitback syncs a store backend directory with a git remote.
// Global git configuration never picks the branch: a clone follows the branch
// it was cloned on (main unless CloneBranch named another; F-0557).
package gitback

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/henriquesakata/cerne/internal/gitaddr"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

var (
	// ErrNothingToCommit is the sentinel for a CommitAndPush with a clean worktree.
	ErrNothingToCommit = errors.New("nothing to commit")
	// ErrNoCommits is the sentinel for a HeadSHA on a repo with an unborn HEAD.
	ErrNoCommits = errors.New("no commits yet")
	// ErrNotRepo is the sentinel for CommitPath when workdir is not a git repo.
	ErrNotRepo = errors.New("not a git repository")
	// ErrOtherStaged is the sentinel for CommitPath when a path other than the
	// target is already staged — committing would sweep it into the pin.
	ErrOtherStaged = errors.New("other staged changes present")
)

const remoteName = "origin"

var mainBranch = plumbing.NewBranchReferenceName("main")

// InitBare creates a bare repository at path with HEAD pointing at main.
func InitBare(path string) error {
	_, err := git.PlainInitWithOptions(path, &git.PlainInitOptions{
		Bare:        true,
		InitOptions: git.InitOptions{DefaultBranch: mainBranch},
	})
	return err
}

// originURL returns the first URL configured for the origin remote of repo.
func originURL(repo *git.Repository) (string, error) {
	remote, err := repo.Remote(remoteName)
	if err != nil {
		return "", err
	}
	urls := remote.Config().URLs
	if len(urls) == 0 {
		return "", fmt.Errorf("remote %q has no URL", remoteName)
	}
	return urls[0], nil
}

// OriginURL returns the origin URL of the working copy at workdir.
func OriginURL(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	return originURL(repo)
}

// IsLocalPath reports whether backend u is a filesystem path rather than a
// remote URL (scheme://… or scp-like git@host:path). A relative one must be
// made absolute before it is cloned: the URL is stored verbatim as origin and
// later git runs inside the cached clone, where the relative path points
// elsewhere (F-0335).
func IsLocalPath(u string) bool {
	return !isSSHURL(u) && !strings.Contains(u, "://")
}

// Clone clones url (which may be a local path) into workdir on branch main.
// An empty remote still yields a usable working copy wired to origin, with
// HEAD pointing at the unborn main branch.
func Clone(url, workdir string) error {
	return CloneBranch(url, workdir, "main")
}

// CloneBranch clones url into workdir on branch (F-0557: a host that forbids
// pushing to main keeps the backend on, say, feature/cerne). Every later
// operation follows the branch the clone is on. A remote that is empty, or
// that lacks branch, yields a working copy wired to origin with HEAD on the
// unborn branch: the first push creates it, and no other branch is touched.
func CloneBranch(url, workdir, branch string) error {
	if !emptyOrAbsent(workdir) {
		// git refuses a target with files in it; go-git takes it, in place.
		return redactErr(cloneOrStart(goGitClone, url, workdir, branch), url)
	}
	clone := goGitClone
	if netFastPath() && !urlCarriesSecret(url) {
		clone = execClone // B-0163: go-git takes minutes on a backend of real size
	}
	// An unfinished clone must never sit at workdir (B-0163): every later
	// command finds its .git and never clones again. It is built in a sibling
	// folder and moved into place when every step passed.
	workdir = filepath.Clean(workdir)
	parent := filepath.Dir(workdir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, filepath.Base(workdir)+".clone-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	built := filepath.Join(tmp, "repo") // made by the clone, with its usual mode
	if err := cloneOrStart(clone, url, built, branch); err != nil {
		return redactErr(err, url)
	}
	return placeClone(built, workdir, url, branch)
}

// placeClone moves a finished clone to workdir, which is absent or empty. When
// another process got there first, its clone stays: that is success if it is
// of the same backend and branch.
func placeClone(clone, workdir, url, branch string) error {
	_ = os.Remove(workdir) // removes only an empty folder
	err := os.Rename(clone, workdir)
	if err == nil {
		return nil
	}
	if origin, oerr := OriginURL(workdir); oerr == nil && sameBackend(origin, url) {
		if current, berr := CurrentBranch(workdir); berr == nil && current == branch {
			return nil
		}
	}
	return fmt.Errorf("moving the finished clone into place: %w", err)
}

// cloneOrStart clones into workdir, or starts the branch there when the remote
// is empty or lacks it.
func cloneOrStart(clone func(url, workdir, branch string) error, url, workdir, branch string) error {
	err := clone(url, workdir, branch)
	if !errors.Is(err, errNoRemoteBranch) {
		return err
	}
	// A failed clone may leave a partial repository behind; workdir is the
	// clone's own directory, so it starts over.
	if err := os.RemoveAll(workdir); err != nil {
		return err
	}
	repo, err := git.PlainInitWithOptions(workdir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName(branch)},
	})
	if err != nil {
		return err
	}
	_, err = repo.CreateRemote(&config.RemoteConfig{
		Name: remoteName,
		URLs: []string{url},
	})
	return err
}

// errNoRemoteBranch is a clone's "nothing to check out there", on either path.
var errNoRemoteBranch = errors.New("remote has no such branch")

func goGitClone(url, workdir, branch string) error {
	auth, err := authFor(url)
	if err != nil {
		return err
	}
	defer telemetry.Network()()
	_, err = git.PlainClone(workdir, false, &git.CloneOptions{
		URL:           url,
		ReferenceName: plumbing.NewBranchReferenceName(branch),
		Auth:          auth,
	})
	if errors.Is(err, transport.ErrEmptyRemoteRepository) || isMissingRef(err) {
		return errNoRemoteBranch
	}
	return wrapAuthHint(err, url)
}

// urlCarriesSecret reports a URL whose userinfo must not reach a process
// argument list.
func urlCarriesSecret(u string) bool { return gitaddr.CarriesSecret(u) }

// emptyOrAbsent reports a target git accepts to clone into.
func emptyOrAbsent(dir string) bool {
	entries, err := os.ReadDir(dir)
	return errors.Is(err, os.ErrNotExist) || (err == nil && len(entries) == 0)
}

// isMissingRef reports a clone that failed only because the remote has no
// such branch.
func isMissingRef(err error) bool {
	var noMatch git.NoMatchingRefSpecError
	return errors.Is(err, plumbing.ErrReferenceNotFound) || errors.As(err, &noMatch)
}

// headBranch is the branch repo's HEAD names, read unresolved so an unborn
// branch still answers. A detached HEAD is an error: the backend clone always
// sits on its branch, and guessing main would push to the wrong one.
func headBranch(repo *git.Repository, workdir string) (string, error) {
	ref, err := repo.Reference(plumbing.HEAD, false)
	if err != nil {
		return "", err
	}
	if ref.Type() != plumbing.SymbolicReference || !ref.Target().IsBranch() {
		return "", fmt.Errorf("backend clone %s has a detached HEAD", workdir)
	}
	return ref.Target().Short(), nil
}

// CommitAll stages all changes (adds, modifications, deletions) and commits
// with msg as "cerne" <cerne@local> — or as the git user when the clone opted
// in (SetCommitAs, F-0557) — WITHOUT pushing. Returns the commit SHA hex;
// ErrNothingToCommit when the worktree is clean. Pushing is split out (Push)
// so the reconcile loop can commit locally, then fetch/rebase/push with retry
// on a concurrent advance.
func CommitAll(workdir, msg string) (string, error) {
	as, err := commitAsOf(workdir)
	if err != nil {
		return "", err
	}
	if as == AsUser {
		return execCommitAll(workdir, msg)
	}
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	if err := wt.AddWithOptions(&git.AddOptions{All: true}); err != nil {
		return "", err
	}
	status, err := wt.Status()
	if err != nil {
		return "", err
	}
	if status.IsClean() {
		return "", fmt.Errorf("%w: %s", ErrNothingToCommit, workdir)
	}
	sig := &object.Signature{Name: "cerne", Email: "cerne@local", When: time.Now()}
	hash, err := wt.Commit(msg, &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		return "", err
	}
	return hash.String(), nil
}

// commitPathsHookAfterAdd, when non-nil, runs between staging and the status
// check in CommitPaths. It exists for tests to inject a concurrent write into
// the shared worktree and pin the race window of F-0121; production leaves it
// nil.
var commitPathsHookAfterAdd func()

// CommitPaths stages and commits EXACTLY paths (modifications, additions and
// deletions) in workdir's repository, with no push — the reconcile commit
// primitive (F-0121). Unlike CommitAll it never sweeps the rest of the
// worktree, so a concurrent process's uncommitted writes in the shared clone
// cannot leak into this commit. ErrNothingToCommit when no declared path
// differs from HEAD; go-git's raw ErrEmptyCommit is mapped to the same
// sentinel, so the generic "cannot create empty commit" never escapes to a
// caller after the guard.
func CommitPaths(workdir string, paths []string, msg string) (string, error) {
	as, err := commitAsOf(workdir)
	if err != nil {
		return "", err
	}
	if gitBin() != "" {
		return execCommitPaths(workdir, paths, msg, as)
	}
	if as == AsUser {
		return "", requireUserIdentity(workdir) // no binary: refused, never the cerne identity
	}
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	for _, p := range paths {
		if _, err := wt.Add(p); err != nil {
			return "", fmt.Errorf("stage %s: %w", p, err)
		}
	}
	if commitPathsHookAfterAdd != nil {
		commitPathsHookAfterAdd()
	}
	status, err := wt.Status()
	if err != nil {
		return "", err
	}
	staged := false
	for _, p := range paths {
		if s := status.File(p).Staging; s != git.Unmodified && s != git.Untracked {
			staged = true
			break
		}
	}
	if !staged {
		return "", fmt.Errorf("%w: %s", ErrNothingToCommit, workdir)
	}
	sig := &object.Signature{Name: "cerne", Email: "cerne@local", When: time.Now()}
	hash, err := wt.Commit(msg, &git.CommitOptions{Author: sig, Committer: sig})
	if errors.Is(err, git.ErrEmptyCommit) {
		return "", fmt.Errorf("%w: %s", ErrNothingToCommit, workdir)
	}
	if err != nil {
		return "", err
	}
	return hash.String(), nil
}

// pushes counts successful Push/PushBranch calls in this process: every backend
// write ends in one, so the CLI can tell a writing command from a reading one
// (F-0347). The project's docs.lock autocommit never pushes, so it never counts.
var pushes atomic.Int64

// Pushes returns how many pushes to the backend succeeded in this process.
func Pushes() int64 { return pushes.Load() }

// Push pushes the clone's branch (main unless CloneBranch named another) to
// the same branch of origin, and no other. NoErrAlreadyUpToDate is not an
// error. A non-fast-forward rejection (the remote advanced) is returned as-is
// so callers can classify it with IsNonFastForward and retry. A refusal by a
// repository rule of the host gains ErrPushRuleViolation and the hint
// (F-0558).
func Push(workdir string) error {
	repo, err := openRepo(workdir)
	if err != nil {
		return err
	}
	branch, err := headBranch(repo, workdir)
	if err != nil {
		return err
	}
	spec := fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch)
	if netFastPath() {
		err := execPushRefspec(workdir, spec)
		if err != nil {
			err = withPushRuleHint(err, remoteText(err.Error()))
		}
		return err
	}
	url, err := originURL(repo)
	if err != nil {
		return err
	}
	auth, err := authFor(url)
	if err != nil {
		return err
	}
	err = runWithNetTimeout("push", func(ctx context.Context) error {
		// Without Progress go-git asks the host for no progress at all, and the
		// hook's own lines — the only place a rule refusal is named — are lost.
		var side strings.Builder
		err := repo.PushContext(ctx, &git.PushOptions{
			RemoteName: remoteName,
			RefSpecs:   []config.RefSpec{config.RefSpec(spec)},
			Auth:       auth,
			Progress:   &side,
		})
		if err == nil || side.Len() == 0 {
			return err
		}
		err = fmt.Errorf("%w\n%s", err, asRemoteLines(side.String()))
		return withPushRuleHint(err, remoteText(err.Error()))
	})
	upToDate := errors.Is(err, git.NoErrAlreadyUpToDate)
	if upToDate {
		err = nil
	}
	if err == nil {
		markSynced(workdir) // F-0156: the elision predicate
		if !upToDate {
			pushes.Add(1)
		}
	}
	return wrapAuthHint(err, url)
}

// PushBranch pushes refs/heads/<branch> to origin — the pin-publication
// primitive (F-0180): the user project's docs.lock pin lives on the project's
// pin_branch, not on the backend's fixed main. NoErrAlreadyUpToDate is not an
// error; a non-fast-forward rejection is returned as-is so callers can
// classify it with IsNonFastForward.
func PushBranch(workdir, branch string) error {
	if netFastPath() {
		return execPushRefspec(workdir, fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch))
	}
	repo, err := openRepo(workdir)
	if err != nil {
		return err
	}
	url, err := originURL(repo)
	if err != nil {
		return err
	}
	auth, err := authFor(url)
	if err != nil {
		return err
	}
	spec := config.RefSpec(fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch))
	err = runWithNetTimeout("push", func(ctx context.Context) error {
		return repo.PushContext(ctx, &git.PushOptions{
			RemoteName: remoteName,
			RefSpecs:   []config.RefSpec{spec},
			Auth:       auth,
		})
	})
	upToDate := errors.Is(err, git.NoErrAlreadyUpToDate)
	if upToDate {
		err = nil
	}
	if err == nil {
		markSynced(workdir)
		if !upToDate {
			pushes.Add(1)
		}
	}
	return wrapAuthHint(err, url)
}

// CommitAndPush stages all changes, commits, and pushes main to origin in one
// step. Returns the commit SHA hex; ErrNothingToCommit when the worktree is
// clean. Retained for callers that do not need the reconcile loop.
func CommitAndPush(workdir, msg string) (string, error) {
	sha, err := CommitAll(workdir, msg)
	if err != nil {
		return "", err
	}
	if err := Push(workdir); err != nil {
		return "", err
	}
	return sha, nil
}

// RemoteHeadSHA returns the commit hex origin's copy of the clone's branch
// points at, without fetching or touching the local worktree; ErrNoCommits
// when the remote has no such branch yet.
func RemoteHeadSHA(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	branch, err := headBranch(repo, workdir)
	if err != nil {
		return "", err
	}
	remote, err := repo.Remote(remoteName)
	if err != nil {
		return "", err
	}
	urls := remote.Config().URLs
	if len(urls) == 0 {
		return "", fmt.Errorf("remote %q has no URL", remoteName)
	}
	auth, err := authFor(urls[0])
	if err != nil {
		return "", err
	}
	listed := telemetry.Network()
	refs, err := remote.List(&git.ListOptions{Auth: auth})
	listed()
	if errors.Is(err, transport.ErrEmptyRemoteRepository) {
		return "", fmt.Errorf("%w: %s", ErrNoCommits, workdir)
	}
	if err != nil {
		return "", wrapAuthHint(err, urls[0])
	}
	for _, ref := range refs {
		if ref.Name() == plumbing.NewBranchReferenceName(branch) {
			return ref.Hash().String(), nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNoCommits, workdir)
}

// RemoteURL returns the configured URL of origin in workdir; an error when the
// directory is not a git repository or has no origin remote.
func RemoteURL(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	remote, err := repo.Remote(remoteName)
	if err != nil {
		return "", err
	}
	urls := remote.Config().URLs
	if len(urls) == 0 {
		return "", fmt.Errorf("remote %q has no URL", remoteName)
	}
	return urls[0], nil
}

// TrackingHeadSHA returns the locally-known origin/<branch> commit hex for
// the clone's branch (the remote-tracking ref last set by Clone/Fetch),
// without any network call. ErrNoCommits when the tracking ref does not exist
// yet (never fetched, an empty remote, or a branch not pushed yet).
func TrackingHeadSHA(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	branch, err := headBranch(repo, workdir)
	if err != nil {
		return "", err
	}
	ref, err := repo.Reference(plumbing.NewRemoteReferenceName(remoteName, branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return "", fmt.Errorf("%w: %s", ErrNoCommits, workdir)
	}
	if err != nil {
		return "", err
	}
	return ref.Hash().String(), nil
}

// FileBlobAt returns the content of relPath (slash-separated) at commit sha.
// The bool is false (with a nil error) when the commit exists but the path does
// not, or when the commit object is absent locally — both are "no such blob",
// which the 3-way reconcile reads as "this side does not have the file".
func FileBlobAt(workdir, sha, relPath string) ([]byte, bool, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return nil, false, err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(sha))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, false, err
	}
	f, err := tree.File(relPath)
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err := f.Contents()
	if err != nil {
		return nil, false, err
	}
	return []byte(data), true, nil
}

// DirNamesAt lists the names directly under dir (slash-separated) at commit
// sha; none when the commit or the folder is not there.
func DirNamesAt(workdir, sha, dir string) ([]string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return nil, err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(sha))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	sub, err := tree.Tree(dir)
	if errors.Is(err, object.ErrDirectoryNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, len(sub.Entries))
	for i, e := range sub.Entries {
		names[i] = e.Name
	}
	return names, nil
}

// ResetHard sets the worktree, index and HEAD (the main branch) to commit sha,
// restoring tracked files AND removing untracked ones (go-git's HardReset
// matches the tree exactly). The reconcile loop uses it to land the worktree on
// the latest remote — fully clean — before re-applying the captured changes.
func ResetHard(workdir, sha string) error {
	defer lockCount.Add(1)
	if gitBin() != "" {
		return execResetHard(workdir, sha)
	}
	repo, err := openRepo(workdir)
	if err != nil {
		return err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	return wt.Reset(&git.ResetOptions{Commit: plumbing.NewHash(sha), Mode: git.HardReset})
}

// Change is one worktree path that differs from HEAD (a modification/addition,
// or a deletion).
type Change struct {
	Path    string // slash-separated, relative to the worktree root
	Deleted bool
}

// WorktreeChanges returns the paths that differ from HEAD, sorted by path. It
// captures a caller's uncommitted mutation (entity JSON, appended events, doc
// content) so the reconcile loop can re-apply it onto the latest remote.
func WorktreeChanges(workdir string) ([]Change, error) {
	if gitBin() != "" {
		return execWorktreeChanges(workdir)
	}
	repo, err := openRepo(workdir)
	if err != nil {
		return nil, err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return nil, err
	}
	status, err := wt.Status()
	if err != nil {
		return nil, err
	}
	var changes []Change
	for p, s := range status {
		if s.Staging == git.Unmodified && s.Worktree == git.Unmodified {
			continue
		}
		deleted := s.Worktree == git.Deleted || s.Staging == git.Deleted
		changes = append(changes, Change{Path: p, Deleted: deleted})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

// IsNonFastForward reports whether err is a push rejection because the remote
// advanced. Neither backend makes a sentinel of most of them: the client's own
// refusal (go-git, or execPushRefspec's wrapping) starts the message, and the
// server's is read from the ref's status line. No other part of the message
// counts, since "remote:" lines carry whatever a server hook printed.
func IsNonFastForward(err error) bool {
	return err != nil && (errors.Is(err, git.ErrNonFastForwardUpdate) ||
		strings.HasPrefix(err.Error(), "non-fast-forward update") ||
		rejectedAsStale(err.Error()))
}

// HeadSHA returns the current HEAD commit hex of workdir; ErrNoCommits when unborn.
func HeadSHA(workdir string) (string, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", err
	}
	ref, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return "", fmt.Errorf("%w: %s", ErrNoCommits, workdir)
	}
	if err != nil {
		return "", err
	}
	return ref.Hash().String(), nil
}

// HeadCommit returns HEAD's commit hex and committer time, so a caller can
// state how old the data it is serving is; ErrNoCommits when unborn.
func HeadCommit(workdir string) (string, time.Time, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return "", time.Time{}, err
	}
	ref, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return "", time.Time{}, fmt.Errorf("%w: %s", ErrNoCommits, workdir)
	}
	if err != nil {
		return "", time.Time{}, err
	}
	c, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return "", time.Time{}, err
	}
	return ref.Hash().String(), c.Committer.When, nil
}

// LastCommitTimes returns, for each slash-separated path (relative to the repo
// root), the committer time of the most recent commit that modified it — its
// blob differs from the same path in the commit's first parent — resolved in a
// single committer-time-ordered walk from HEAD that stops once every path is
// found. Paths with no history are absent from the result; ErrNoCommits when
// HEAD is unborn. It compares blob hashes per path instead of diffing whole
// trees, which is what keeps it fast over long histories (go-git's per-commit
// FileName diff is ~35x slower). Git commit times have one-second resolution.
func LastCommitTimes(workdir string, paths []string) (map[string]time.Time, error) {
	repo, err := openRepo(workdir)
	if err != nil {
		return nil, err
	}
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, fmt.Errorf("%w: %s", ErrNoCommits, workdir)
	}
	if err != nil {
		return nil, err
	}
	iter, err := repo.Log(&git.LogOptions{From: head.Hash(), Order: git.LogOrderCommitterTime})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	result := make(map[string]time.Time, len(paths))
	pending := make(map[string]bool, len(paths))
	for _, p := range paths {
		pending[p] = true
	}
	for len(pending) > 0 {
		c, err := iter.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		tree, err := c.Tree()
		if err != nil {
			return nil, err
		}
		var parent *object.Tree
		if c.NumParents() > 0 {
			if p, err := c.Parent(0); err == nil {
				parent, _ = p.Tree()
			}
		}
		for path := range pending {
			h, ok := treeEntryHash(tree, path)
			if !ok {
				continue // absent here: a newer commit modified it, or it never existed
			}
			if ph, pok := treeEntryHash(parent, path); !pok || ph != h {
				result[path] = c.Committer.When // created or changed at this commit
				delete(pending, path)
			}
		}
	}
	return result, nil
}

// treeEntryHash returns the blob hash of a slash-separated path within tree; a
// nil tree (e.g. a root commit's missing parent) or a missing entry is absent.
func treeEntryHash(tree *object.Tree, path string) (plumbing.Hash, bool) {
	if tree == nil {
		return plumbing.ZeroHash, false
	}
	e, err := tree.FindEntry(path)
	if err != nil {
		return plumbing.ZeroHash, false
	}
	return e.Hash, true
}
