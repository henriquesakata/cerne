package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/oslock"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// queueApplyLock is the lock whose holder alone applies the queue.
const queueApplyLock = "queue.lock"

// queueHookBeforeRemove, queueHookBeforeRelease and queueHookBeforeDrop are
// tests' seams: between a request's push and its removal, between an owner's
// last request and its release of the lock, and between a drop asked and the
// lock it takes.
var queueHookBeforeRemove, queueHookBeforeRelease, queueHookBeforeDrop, queueHookBeforeWait, queueHookBeforeSave func()

// queueNow is the clock read when a request is settled or a try fails.
var queueNow = time.Now

// ApplyQueue is the queue's own process: it applies what waits for the clone at
// repoDir unless another process is at it, or one of its tries failed less than
// a minute ago.
func ApplyQueue(repoDir string, now time.Time) error {
	if failedLately(repoDir, now) {
		return nil
	}
	applied, err := ownQueue(repoDir, false)
	if applied {
		refreshIndex(repoDir, true)
	}
	return err
}

// ownQueue applies what waits, as the queue's owner; wait says to wait for the
// lock instead of leaving the work to its holder. Every owner lists again after
// releasing the lock: a request that arrived while it was finishing found the
// lock taken, and must not wait for another call. applied reports that a
// request was written; the index is the caller's to refresh.
func ownQueue(repoDir string, wait bool) (applied bool, err error) {
	for {
		n, err := waiting(repoDir)
		if err != nil || n == 0 {
			return applied, err
		}
		wrote, held, err := applyAsOwner(repoDir, wait)
		applied = applied || wrote
		if held || err != nil {
			return applied, err
		}
	}
}

// applyAsOwner applies what waits under the queue's lock; held reports that it
// did not wait and another process has it.
func applyAsOwner(repoDir string, wait bool) (applied, held bool, err error) {
	lock, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		return false, false, err
	}
	defer func() { _ = lock.Close() }()
	if wait {
		err = waitForQueue(lock)
	} else {
		err = oslock.TryLock(lock)
	}
	if errors.Is(err, oslock.ErrHeld) {
		return false, true, nil
	} else if err != nil {
		return false, false, err
	}
	applied, err = applyPending(repoDir)
	if queueHookBeforeRelease != nil {
		queueHookBeforeRelease()
	}
	return applied, false, err
}

// waitForQueue takes the queue's lock after its owner; the wait is cerne's own
// time, never network (F-0806 crit. 14).
func waitForQueue(lock *os.File) error {
	defer telemetry.LockWait()()
	if queueHookBeforeWait != nil {
		queueHookBeforeWait()
	}
	return oslock.Lock(lock)
}

// waiting is how many requests are still to be applied.
func waiting(repoDir string) (int, error) {
	all, err := readQueue(repoDir)
	n := 0
	for _, r := range all {
		if r.Aside == "" {
			n++
		}
	}
	return n, err
}

// applyPending applies the waiting requests in the order they arrived. One the
// backend refuses is set aside and the others go on; any other failure stops
// it, with that request and the ones behind it still waiting, and marks the
// failed try. The caller holds the queue's lock.
func applyPending(repoDir string) (applied bool, err error) {
	all, err := readQueue(repoDir)
	if err != nil {
		return false, err
	}
	rd := round{repoDir: repoDir}
	for _, r := range all {
		if r.Aside != "" {
			continue
		}
		refused, err := rd.apply(r)
		applied = applied || refused == nil && err == nil
		if err := settle(repoDir, r, refused, err); err != nil {
			MarkQueueFailed(repoDir, queueNow())
			return applied, &heldError{r.Code, r.says().what, err}
		}
	}
	_ = os.Remove(failMark(repoDir))
	return applied, nil
}

// round is one pass of the queue's owner over what waits: the clone it writes,
// and whether it already fetched.
type round struct {
	repoDir string
	fetched bool
}

// settle takes r out of the queue's head after a try: written, set aside for
// refused, or kept when err came from outside. Every try counts.
func settle(repoDir string, r queued, refused, err error) error {
	r.Tries++
	switch {
	case refused != nil:
		r.Aside, r.LastError = oneLine(refused.Error()), ""
		if err := saveRequest(r); err != nil {
			return err
		}
	case err != nil:
		r.LastError = err.Error()
		_ = saveRequest(r) // best effort: the request waits either way
		return err
	default:
		if queueHookBeforeRemove != nil {
			queueHookBeforeRemove()
		}
		if err := os.Remove(r.file); err != nil {
			return err
		}
	}
	logOutcome(repoDir, r, queueNow())
	return nil
}

var (
	// errAlreadyWritten stops a mutation whose request the backend already has.
	errAlreadyWritten = errors.New("already written")
	// errOtherBranch sets aside a request made before the project moved.
	errOtherBranch = errors.New("it was made for the backend branch")
)

// apply lands r on the backend in one commit that carries its code,
// unless the remote branch already has one that does. refused is a rule of the
// backend, or of the server that hosts it, saying no; err is any other failure. It writes to the clone only: no
// project folder, .docs/ or docs.lock.
func (rd *round) apply(r queued) (refused, err error) {
	repoDir := rd.repoDir
	// The branch is the request's own: this one is never going to apply.
	if err := gitback.CheckBranch(repoDir, r.Branch); errors.Is(err, gitback.ErrBranchMismatch) {
		return fmt.Errorf("%w %s; run its command again and drop it, or retry it once the project is back on that branch", errOtherBranch, r.Branch), nil
	}
	err = gitback.WithLock(gitback.LockPath(repoDir), func() error {
		base, err := rd.ready(r)
		if err != nil {
			return err
		}
		_, conflicts, _, err := remintLocked(nil, repoDir, base, "", nil, func() (string, error) {
			// Looked for on every run: a push of this request given up for
			// lost may land while this one races it.
			if found, err := inBackend(repoDir, r); err != nil {
				return "", err
			} else if found {
				return "", errAlreadyWritten
			}
			msg, err := r.says().mutate(repoDir)
			if err != nil && !systemError(err) {
				refused = err
			}
			return msg + "\n\n" + requestMark + r.Code, err
		}, true, ErrIDRaceLost)
		if errors.Is(err, errAlreadyWritten) {
			return nil
		}
		if err == nil && len(conflicts) > 0 {
			err = &ConflictError{Conflicts: conflicts}
		}
		return err
	})
	if refused == nil && gitback.IsPushDeclined(err) {
		refused = err // the server refuses this commit every time
	}
	if refused != nil {
		return refused, nil
	}
	return nil, err
}

// inBackend reports whether the remote branch, as the clone last saw it, has a
// commit with r's code. No network.
func inBackend(repoDir string, r queued) (bool, error) {
	tip, err := gitback.TrackingHeadSHA(repoDir)
	if err != nil {
		return false, err
	}
	return gitback.CommitHasLine(repoDir, tip, r.Birth, requestMark+r.Code)
}

// ready puts the clone on r's branch and identity, clean, and returns the
// commit to apply it on: the remote's tip, fetched once per round. Only the
// queue's lock holder applies codes, so the fetch before the first request
// covers the search of the others.
func (rd *round) ready(r queued) (string, error) {
	repoDir := rd.repoDir
	as := gitback.AsCerne
	if r.AsUser {
		as = gitback.AsUser
	}
	if err := gitback.CheckBranch(repoDir, r.Branch); err != nil {
		return "", err
	}
	if err := gitback.SetCommitAs(repoDir, as); err != nil {
		return "", err
	}
	if err := dropOrphan(repoDir); err != nil {
		return "", err
	}
	base, err := gitback.HeadSHA(repoDir)
	if err != nil {
		return "", err
	}
	if err := gitback.ResetHard(repoDir, base); err != nil {
		return "", err
	}
	if rd.fetched {
		return base, nil
	}
	base, err = fastForwardToOrigin(nil, repoDir, base)
	rd.fetched = err == nil
	return base, err
}

// systemError reports an error of this machine, not of the request: what the
// filesystem or the system refused may pass on the next try.
func systemError(err error) bool {
	var path *fs.PathError
	var link *os.LinkError
	var call *os.SyscallError
	return errors.As(err, &path) || errors.As(err, &link) || errors.As(err, &call)
}

// appendEvent appends ev with the provenance r was born under, not the one of
// this process. Its id comes from the request: two pushes of one request write
// the same line, which the merge of the event log keeps once.
func (r queued) appendEvent(repoDir string, ev domain.Event) error {
	p := maps.Clone(r.Origin)
	if p == nil {
		p = map[string]string{}
	}
	maps.Copy(p, ev.Payload)
	ev.Payload = p
	sum := sha256.Sum256([]byte(r.Code + " " + ev.EntityID + " " + ev.Type))
	ev.ID = hex.EncodeToString(sum[:8])
	return store.AppendStampedEvent(repoDir, ev)
}
