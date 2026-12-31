package app

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"strings"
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
	return ownQueue(repoDir, false)
}

// ownQueue applies what waits, as the queue's owner; wait says to wait for the
// lock instead of leaving the work to its holder. Every owner lists again after
// releasing the lock: a request that arrived while it was finishing found the
// lock taken, and must not wait for another call.
func ownQueue(repoDir string, wait bool) error {
	for {
		n, err := waiting(repoDir)
		if err != nil || n == 0 {
			return err
		}
		if held, err := applyAsOwner(repoDir, wait); held || err != nil {
			return err
		}
	}
}

// applyAsOwner applies what waits under the queue's lock; held reports that it
// did not wait and another process has it.
func applyAsOwner(repoDir string, wait bool) (held bool, err error) {
	lock, err := queueLock(repoDir, queueApplyLock)
	if err != nil {
		return false, err
	}
	defer func() { _ = lock.Close() }()
	if wait {
		err = waitForQueue(lock)
	} else {
		err = oslock.TryLock(lock)
	}
	if errors.Is(err, oslock.ErrHeld) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	// An owner that waited is a write on the spot: it refreshes the index once,
	// for what was drained and for itself.
	err = applyPending(repoDir, !wait)
	if queueHookBeforeRelease != nil {
		queueHookBeforeRelease()
	}
	return false, err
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
func applyPending(repoDir string, refresh bool) error {
	all, err := readQueue(repoDir)
	if err != nil {
		return err
	}
	applied, fetched := false, false
	for _, r := range all {
		if r.Aside != "" {
			continue
		}
		refused, err := applyRequest(repoDir, r, &fetched)
		applied = applied || refused == nil && err == nil
		if err := settle(repoDir, r, refused, err); err != nil {
			MarkQueueFailed(repoDir, queueNow())
			return &heldError{r.Code, r.what(), err}
		}
	}
	_ = os.Remove(failMark(repoDir))
	if applied && refresh {
		refreshIndex(repoDir, true)
	}
	return nil
}

// settle takes r out of the queue's head after a try: written, set aside for
// refused, or kept with one more try counted when err came from outside.
func settle(repoDir string, r queued, refused, err error) error {
	switch {
	case refused != nil:
		r.Aside = refused.Error()
		if err := saveRequest(r); err != nil {
			return err
		}
	case err != nil:
		r.Tries++
		_ = saveRequest(r) // the count is only a measure: the request waits either way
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

// applyRequest lands r on the backend in one commit that carries its code,
// unless the remote branch already has one that does. refused is the backend's
// rule saying no; err is any other failure. It writes to the clone only: no
// project folder, .docs/ or docs.lock. fetched says the round already fetched.
func applyRequest(repoDir string, r queued, fetched *bool) (refused, err error) {
	err = gitback.WithLock(gitback.LockPath(repoDir), func() error {
		base, err := readyFor(repoDir, r, fetched)
		if err != nil {
			return err
		}
		tip, err := gitback.TrackingHeadSHA(repoDir)
		if err != nil {
			return err
		}
		line := requestMark + r.Code
		if found, err := gitback.CommitHasLine(repoDir, tip, r.Birth, line); err != nil || found {
			return err
		}
		_, conflicts, _, err := remintLocked(nil, repoDir, base, "", nil, func() (string, error) {
			msg, err := r.mutate(repoDir)
			if err != nil && !systemError(err) {
				refused = err
			}
			return msg + "\n\n" + line, err
		}, true, ErrIDRaceLost)
		if err == nil && len(conflicts) > 0 {
			err = &ConflictError{Conflicts: conflicts}
		}
		return err
	})
	if refused != nil {
		return refused, nil
	}
	return nil, err
}

// readyFor puts the clone on r's branch and identity, clean, and returns the
// commit to apply it on: the remote's tip, fetched once per round. Only the
// queue's lock holder applies codes, so the fetch before the first request
// covers the search of the others.
func readyFor(repoDir string, r queued, fetched *bool) (string, error) {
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
	if *fetched {
		return base, nil
	}
	base, err = fastForwardToOrigin(nil, repoDir, base)
	*fetched = err == nil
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

// mutate writes r into the clone, under the rules of the command it came from,
// and returns the commit message.
func (r queued) mutate(repoDir string) (string, error) {
	switch r.Kind {
	case queuedLog:
		e := store.LogEntry{UTC: r.At.Format(time.RFC3339), Actor: r.Actor, RecordedBy: r.By, Text: r.Text}
		return saveLogEntry(repoDir, r.Work, &e)
	case queuedFeedback, queuedFeedbackSkip:
		return r.mutateAnswer(repoDir)
	case queuedSkip:
		if err := checkSkips(repoDir, r.IDs, r.CoveredBy); err != nil {
			return "", err
		}
		for _, ev := range skipEvents(r.IDs, r.CoveredBy, r.Reason, r.EventActor, r.At) {
			if err := r.appendEvent(repoDir, ev); err != nil {
				return "", err
			}
		}
		return skipMessage(r.IDs), nil
	}
	return "", fmt.Errorf("%w: %q", errQueuedKind, r.Kind)
}

// mutateAnswer writes a card's answer, checking both halves before either.
func (r queued) mutateAnswer(repoDir string) (string, error) {
	a := cardAnswer{id: r.Card, helped: r.Helped, noise: r.Noise, contexts: r.Contexts, actor: r.EventActor, at: r.At}
	if err := checkFeedbackCard(repoDir, r.Card); err != nil {
		return "", err
	}
	if r.Kind == queuedFeedbackSkip {
		a.skip = r.Reason
		if err := checkSkips(repoDir, []string{r.Card}, nil); err != nil {
			return "", err
		}
	}
	return a.message(), a.record(func(ev domain.Event) error { return r.appendEvent(repoDir, ev) })
}

var errQueuedKind = errors.New("this cerne does not know the kind of the queued request")

// appendEvent appends ev with the provenance r was born under, not the one of
// this process.
func (r queued) appendEvent(repoDir string, ev domain.Event) error {
	p := maps.Clone(r.Origin)
	if p == nil {
		p = map[string]string{}
	}
	maps.Copy(p, ev.Payload)
	ev.Payload = p
	return store.AppendStampedEvent(repoDir, ev)
}

// what says in a few words what r writes.
func (r queued) what() string {
	switch r.Kind {
	case queuedLog:
		return "work log on " + r.Work
	case queuedFeedback:
		return "note feedback on " + r.Card
	case queuedFeedbackSkip:
		return "note feedback and learnings skip on " + r.Card
	case queuedSkip:
		return "learnings skip of " + strings.Join(r.IDs, ", ")
	}
	return "unknown request"
}
