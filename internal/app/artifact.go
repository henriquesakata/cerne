package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// SaveArtifact writes an artifact file under content/artifacts/<id>/ in the
// backend clone (creating the directory when needed), then commits, pushes
// and refreshes the docs.lock snapshot. A byte-identical write leaves the
// worktree clean and is treated as a successful no-op.
func SaveArtifact(repoDir, projDir, id, name string, data []byte) error {
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		dir := filepath.Join(repoDir, "content", "artifacts", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: update artifact %s/%s", id, name), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil // backend already had exactly this content
	}
	return err
}

// CommitAndSnapshot lands the backend clone's pending mutation on the latest
// origin/main and pushes it, then rewrites the docs.lock snapshot in projDir to
// the new HEAD. Since F-0122 every app mutation runs through MutateAndSnapshot
// (writes inside the lock) — this remains only for `cerne compile`, whose LLM
// synthesis writes pages as it goes and cannot hold the lock for minutes.
// It routes through the reconcile core, so it holds
// the backend lock (serializing concurrent local processes on the shared clone),
// merges per document, union-merges the append-only event log, and retries on a
// concurrent advance. ErrNothingToCommit when the worktree is clean; a
// *ConflictError when the same document changed locally and remotely. When the
// project opts in (.cernerc autocommit_lock), the snapshot tail also commits the
// freshly-pinned docs.lock.
func CommitAndSnapshot(repoDir, projDir, msg string) error {
	return CommitHeldAndSnapshot(repoDir, projDir, msg, func() {})
}

// CommitHeldAndSnapshot is CommitAndSnapshot of what was written under
// HoldQueue: release runs once the changes are read, before the commit, which
// waits for the queue itself (F-0806).
func CommitHeldAndSnapshot(repoDir, projDir, msg string, release func()) error {
	base, err := gitback.HeadSHA(repoDir)
	if errors.Is(err, gitback.ErrNoCommits) {
		base = ""
	} else if err != nil {
		return err
	}
	// Capture the domain op's writes BEFORE the reconcile resets the worktree.
	changes, err := captureChanges(repoDir)
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		return fmt.Errorf("%w: %s", gitback.ErrNothingToCommit, repoDir)
	}
	release()
	_, conflicts, err := ReconcileCommitPush(repoDir, projDir, base, msg, changes)
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return &ConflictError{Conflicts: conflicts}
	}
	return nil
}

// MutateAndSnapshot runs a domain mutation and its commit+push as ONE critical
// section of the backend lock (F-0121): reset to a clean HEAD (leftover
// uncommitted state from a crashed process never rides along), run mutate
// (which writes to the worktree and returns the commit message — minted ids may
// be part of it), capture exactly those writes, then reconcile/commit/push via
// the same per-document core as CommitAndSnapshot. Unlike CommitAndSnapshot,
// a concurrent local process can neither sweep this mutation's half-written
// state nor interleave an id mint with it. A failed mutate leaves no partial
// writes behind (best-effort reset). Same tail semantics: ErrNothingToCommit
// when mutate changed nothing, *ConflictError on a same-document collision,
// docs.lock snapshot refreshed on success.
// CONTRACT: mutate may run more than once (re-mint, F-0356: when every conflict
// is on a path it created, it is redone on the new remote tip); it only writes
// into the clone and has no effect outside it (no stdout/stderr, no project
// files, no network, no ledger) and must reset any state it captures.
// It mints its own telemetry Op (kind "backend") so CLI one-shots record
// phases too; the server path uses MutateAndSnapshotOp with the request's Op.
func MutateAndSnapshot(repoDir, projDir string, mutate func() (string, error)) error {
	return mutateAndSnapshot(repoDir, projDir, false, mutate)
}

// mutateAndSnapshotLatest is MutateAndSnapshot on a clone first fast-forwarded
// to origin, so mutate compares against the backend, not a cache that may trail
// it: a mutation that reports ErrNothingToCommit — "unchanged" — is then true of
// origin, not just of this clone (F-0328 critic C3). It costs one fetch.
func mutateAndSnapshotLatest(repoDir, projDir string, mutate func() (string, error)) error {
	return mutateAndSnapshot(repoDir, projDir, true, mutate)
}

func mutateAndSnapshot(repoDir, projDir string, latest bool, mutate func() (string, error)) error {
	op := telemetry.StartOp("backend")
	err := mutateAndSnapshotOp(op, repoDir, projDir, latest, mutate)
	status := "ok"
	if err != nil && !errors.Is(err, errDryRun) { // a dry run that passed (F-0725)
		status = "error"
	}
	op.End(status)
	return err
}

// MutateAndSnapshotOp is MutateAndSnapshot recording its phases (lock_wait,
// reset, mutate, then the reconcile loop's fetch/merge/commit/push, snapshot)
// on the caller's Op (F-0149) — nil-safe, the caller owns End().
func MutateAndSnapshotOp(op *telemetry.Op, repoDir, projDir string, mutate func() (string, error)) error {
	return mutateAndSnapshotOp(op, repoDir, projDir, false, mutate)
}

func mutateAndSnapshotOp(op *telemetry.Op, repoDir, projDir string, latest bool, mutate func() (string, error)) error {
	var head string
	var conflicts []Conflict
	var remints map[string]string
	indexDrained, err := drainQueue(repoDir)
	defer indexDrained()
	if err != nil {
		return err
	}
	stopLockWait := op.Phase("lock_wait")
	lockErr := gitback.WithLock(gitback.LockPath(repoDir), func() error {
		stopLockWait()
		if err := SyncBackend(repoDir, projDir); err != nil {
			return err
		}
		base, err := gitback.HeadSHA(repoDir)
		if errors.Is(err, gitback.ErrNoCommits) {
			base = ""
		} else if err != nil {
			return err
		}
		if base != "" {
			stop := op.Phase("reset")
			err := gitback.ResetHard(repoDir, base)
			stop()
			if err != nil {
				return err
			}
		}
		if latest && base != "" {
			if base, err = fastForwardToOrigin(op, repoDir, base); err != nil {
				return err
			}
		}
		// A mint whose id was taken upstream is redone on the new tip (F-0356).
		head, conflicts, remints, err = remintLocked(op, repoDir, base, "", nil, mutate, true, ErrIDRaceLost)
		return err
	})
	if lockErr != nil {
		return lockErr
	}
	if len(conflicts) > 0 {
		return &ConflictError{Conflicts: conflicts}
	}
	if RemintNotice != nil {
		for _, o := range slices.Sorted(maps.Keys(remints)) {
			RemintNotice(o, remints[o])
		}
	}
	if head != "" {
		stop := op.Phase("snapshot")
		err := updateSnapshot(repoDir, projDir, head)
		stop()
		if err == nil {
			refreshIndex(repoDir, true)
		}
		return err
	}
	return nil
}

// refreshIndex brings the local search index up to the clone's HEAD,
// re-indexing the entities that changed since the head the INDEX last recorded
// (not the project snapshot, which a failed refresh would have advanced past
// the gap); with no recorded head or a failing diff it rebuilds whole. It runs
// under the backend lock and reads HEAD itself (B-0105): another process may
// have moved the clone since the caller's write, and indexing up to the
// write's head while index.Update stamps the clone's would leave a stamp whose
// changes were never indexed — which the next catch-up then trusts — and,
// unlocked, could read the files mid-reset of that process's SafePull.
//
// build says what to do with no index yet: a write builds it whole, so what
// it wrote is findable with no pull (F-0394); a refresh leaves it, since
// search and ask build it on first use (F-0575). An index that cannot be
// refreshed reaches IndexNotice, never the caller, and keeps the recorded head
// where it was so the next refresh heals the gap; a lock or HEAD it cannot get
// is told only after a write — a refresh just skips, and the next one heals.
func refreshIndex(repoDir string, build bool) {
	dbPath := project.IndexPathForRepo(repoDir)
	if _, err := os.Stat(dbPath); err != nil && !build {
		return
	}
	err := gitback.WithLockRenewed(gitback.LockPath(repoDir), func() error {
		head, err := gitback.HeadSHA(repoDir)
		if err != nil {
			return err
		}
		old, ok := index.IndexedHead(dbPath)
		var paths []string // what changed from old to head, when read
		if !ok || old != head {
			updated := false
			if ok {
				paths, err = updateIndex(repoDir, dbPath, old, head)
				updated = err == nil
			}
			if !updated {
				if err := index.Rebuild(repoDir, dbPath, time.Now()); err != nil {
					IndexNotice(err)
				}
			}
		}
		if build {
			tellWritten(repoDir, old, head, paths)
		}
		return nil
	})
	if err != nil && build {
		IndexNotice(err)
	}
}

// DocsWritten, when set (by the CLI, for one command), is told the backend
// paths the commit of a write changed over parent, so their .docs/ copies are
// renewed (F-0805). Only that commit: a copy renewed with what another machine pushed
// would be written over by the next edit of a reader who never saw it.
var DocsWritten func(repoDir, parent string, paths []string)

// tellWritten hands DocsWritten what head changed over its parent. That is
// what the index update read when the index was at the parent; else (others'
// commits in between, no index, another process first) git is asked again.
// ponytail: a commit another process lands on the clone between the write and
// this is taken for the write's; pass the write's head down if it ever matters.
func tellWritten(repoDir, old, head string, paths []string) {
	if DocsWritten == nil {
		return
	}
	parent, err := gitback.FirstParent(repoDir, head)
	if err != nil {
		return // a first commit: nothing was pulled to renew
	}
	if paths == nil || old != parent {
		paths, _ = gitback.ChangedPaths(repoDir, parent, head)
	}
	DocsWritten(repoDir, parent, paths)
}

// errLogRewritten makes the index be built whole: the event log lost a line.
var errLogRewritten = errors.New("the event log was rewritten; rebuild the index")

// updateIndex redoes in the index at dbPath what changed from commit old to
// head, and returns the paths that changed, even with an error, which means
// the index must be built whole. The caller holds the lock of the clone at
// repoDir.
func updateIndex(repoDir, dbPath, old, head string) ([]string, error) {
	paths, err := gitback.ChangedPaths(repoDir, old, head)
	if err != nil {
		return nil, err
	}
	blobs, err := changedBlobs(repoDir, old, head, paths)
	if err != nil {
		return paths, err
	}
	told, rewritten := eventEntityIDs(blobs, old, head, paths)
	if rewritten {
		return paths, errLogRewritten
	}
	ids := slices.Concat(index.IDsFromPaths(paths), told,
		parentIDs(repoDir, blobs, old, paths), informedIDs(repoDir, blobs, old, paths))
	return paths, index.Update(repoDir, dbPath, ids, time.Now())
}

// indexBuilding holds one mutex per index path, so the questions of one process
// wait for its build instead of giving up on the backend lock (B-0197).
var indexBuilding sync.Map

// EnsureIndex leaves a usable search index at dbPath, building it at most once
// for the callers that found none: the first search or ask and the ui's first
// query. It checks, takes the lock and checks again before building. missing,
// when not nil, runs at most once and gives the sync time the build records: at
// the first check, before any wait, or just before the build when that check
// found the database busy, which is no reason to build nor to say so.
func EnsureIndex(repoDir, dbPath string, missing func() time.Time) error {
	has, err := usableIndex(dbPath)
	if has || (err != nil && !errors.Is(err, index.ErrBusy)) {
		return err
	}
	syncedAt := sync.OnceValue(func() time.Time {
		if missing == nil {
			return time.Time{}
		}
		return missing()
	})
	if err == nil {
		syncedAt()
	}
	mu, _ := indexBuilding.LoadOrStore(dbPath, new(sync.Mutex))
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if has, _ := usableIndex(dbPath); has {
		return nil // built while this one waited: no need for the lock
	}
	return gitback.WithLockRenewed(gitback.LockPath(repoDir), func() error {
		has, err := usableIndex(dbPath)
		if has || errors.Is(err, index.ErrBusy) {
			return nil // the caller's own query waits for the writer
		}
		if err != nil {
			return err
		}
		return index.Rebuild(repoDir, dbPath, syncedAt())
	})
}

// usableIndex is index.CheckWorks of an index that may not exist yet.
func usableIndex(dbPath string) (bool, error) {
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return index.CheckWorks(dbPath)
}

// rebuildIndex builds the search index whole under the backend lock (B-0106),
// whatever is at dbPath. Unlocked, it could read the clone mid-reset of another
// process's SafePull and stamp the new head on the old content, which every
// later refresh trusts.
// ponytail: holds the lock for the whole build (seconds on a large backend),
// so the project's other cerne processes wait that long; if that wait ever
// matters, index from the HEAD commit's tree instead of the worktree, which no
// reset can tear, and drop the lock.
func rebuildIndex(repoDir, dbPath string, syncedAt time.Time) error {
	return gitback.WithLockRenewed(gitback.LockPath(repoDir), func() error {
		return index.Rebuild(repoDir, dbPath, syncedAt)
	})
}

// indexWholeEvery is how old the last whole build may be before the pull does
// it again: what an update cannot see heals there (F-0805).
const indexWholeEvery = 7 * 24 * time.Hour

// PullIndex leaves the search index at dbPath holding the clone's HEAD, synced
// at now, for cerne pull: it redoes what changed since the indexed commit, and
// builds whole when that cannot give what a whole build would. It runs under
// the backend lock, renewed while it builds.
func PullIndex(repoDir, dbPath string, now time.Time) error {
	return gitback.WithLockRenewed(gitback.LockPath(repoDir), func() error {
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
	_, err = updateIndex(repoDir, dbPath, old, head)
	return err == nil
}

// ErrIDRaceLost is returned when a re-minted id kept colliding with another
// session's past autoWorkRemintRounds redos.
var ErrIDRaceLost = errors.New("id race lost 3 times; run 'cerne pull' and retry")

// RemintNotice, when set (by the CLI root), is told each id a one-shot command
// minted that was taken upstream, with the id it registered instead, in stable
// order. Called from the shared tail, so the server's MutateAndSnapshotOp path
// reaches it too: the `ui` process logs the line on its own stderr, never in
// the HTTP response.
var RemintNotice func(oldID, newID string)

// IndexNotice is told why the local search index could not be refreshed after
// a write that already reached the backend, or after a refresh moved the clone
// (F-0575). The write stands: the index is derived and `cerne pull` brings it up
// to date (F-0394). The CLI root wires it to stderr.
var IndexNotice = func(error) {}

// fastForwardToOrigin fetches and, when origin is ahead of base, moves the
// clone onto it, returning the new base. A clone that diverged from origin
// stays at base: that case belongs to the reconcile loop. An unsent commit of a
// queued request is left first (F-0806).
func fastForwardToOrigin(op *telemetry.Op, repoDir, base string) (string, error) {
	if err := dropOrphan(repoDir); err != nil {
		return base, err
	}
	if head, err := gitback.HeadSHA(repoDir); err == nil {
		base = head
	}
	stop := op.Phase("fetch")
	err := gitback.Fetch(repoDir)
	stop()
	if err != nil {
		return base, err
	}
	theirs, err := gitback.TrackingHeadSHA(repoDir)
	if errors.Is(err, gitback.ErrNoCommits) || (err == nil && theirs == base) {
		return base, nil
	}
	if err != nil {
		return base, err
	}
	if ahead, err := gitback.IsAncestor(repoDir, base, theirs); err != nil || !ahead {
		return base, err
	}
	if err := gitback.ResetHard(repoDir, theirs); err != nil {
		return base, err
	}
	return theirs, nil
}

// PinAllowed reports whether the committed docs.lock pin may be written in
// projDir: never from normal client operations when pin_writer is "ci";
// otherwise always when the project sets no pin_branch (pre-0102 behavior), or
// only on that branch — feature branches never touch docs.lock, so MRs stop
// conflicting on it (F-0102/F-0198). Shared by the mutation tail
// (updateSnapshot) and `cerne pull`. Best-effort like autocommitLock: an
// unreadable config or a non-git projDir behaves as unrestricted, so a
// misconfiguration never silently stops the pin. A detached HEAD resolves to
// "" and therefore never matches.
func PinAllowed(projDir string) bool {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil {
		return true
	}
	if cfg.PinWriter == "ci" {
		return false
	}
	if cfg.PinBranch == "" {
		return true
	}
	branch, err := gitback.CurrentBranch(projDir)
	if err != nil {
		return true
	}
	return branch == cfg.PinBranch
}

// autocommitLock commits the just-written project-side docs.lock when the
// project opts in via .cernerc (autocommit_lock = true). Best-effort by design:
// a missing/unreadable config, an opt-out, a non-git project, an unchanged lock,
// or pre-staged user changes are all no-ops — the pin is skipped, never failing
// the backend mutation that already succeeded.
func autocommitLock(projDir string) error {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil || !cfg.AutocommitLock {
		return nil
	}
	_, err = gitback.CommitPath(projDir, "docs.lock", "chore(docs): pin docs.lock", CommitAs(cfg))
	if errors.Is(err, gitback.ErrNothingToCommit) ||
		errors.Is(err, gitback.ErrNotRepo) ||
		errors.Is(err, gitback.ErrOtherStaged) {
		return nil
	}
	return err
}
