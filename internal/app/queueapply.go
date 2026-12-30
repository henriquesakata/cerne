package app

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// applyQueue applies the requests waiting for the clone at repoDir.
func applyQueue(repoDir string, now time.Time) error {
	return applyPending(repoDir)
}

// applyPending applies the waiting requests in the order they arrived. One the
// backend refuses is set aside and the others go on; any other failure stops
// it, with that request and the ones behind it still waiting. The caller holds
// the queue's lock.
func applyPending(repoDir string) error {
	all, err := readQueue(repoDir)
	if err != nil {
		return err
	}
	applied := false
	for _, r := range all {
		if r.Aside != "" {
			continue
		}
		refused, err := applyRequest(repoDir, r)
		switch {
		case refused != nil:
			r.Aside = refused.Error()
			err = saveRequest(r)
		case err == nil:
			applied = true
			err = os.Remove(r.file)
		}
		if err != nil {
			return err
		}
	}
	if applied {
		refreshIndex(repoDir, true)
	}
	return nil
}

// applyRequest lands r on the backend in one commit that carries its code,
// unless the remote branch already has one that does. refused is the backend's
// rule saying no; err is any other failure. It writes to the clone only: no
// project folder, .docs/ or docs.lock.
func applyRequest(repoDir string, r queued) (refused, err error) {
	err = gitback.WithLock(gitback.LockPath(repoDir), func() error {
		base, err := readyFor(repoDir, r)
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

// readyFor puts the clone on r's branch and identity, clean, at the remote's
// tip as fetched now, and returns that commit.
func readyFor(repoDir string, r queued) (string, error) {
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
	return fastForwardToOrigin(nil, repoDir, base)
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
	case queuedFeedback:
		if err := checkFeedbackCard(repoDir, r.Card); err != nil {
			return "", err
		}
		ev, err := feedbackEvent(r.Card, r.Helped, r.Noise, r.Contexts, r.EventActor, r.At)
		if err != nil {
			return "", err
		}
		return "cerne: note feedback on " + r.Card, r.appendEvent(repoDir, ev)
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
