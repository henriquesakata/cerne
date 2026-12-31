package app

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/oslock"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// The write queue (F-0806): a write whose answer nobody uses is checked on the
// local copy, kept as one file per request in the project's cache, and applied
// later.

// The kinds of write the queue takes.
const (
	queuedLog      = "worklog"
	queuedFeedback = "feedback"
	queuedSkip     = "skip"
)

// queuedArgs is what the caller asked for; two requests of a session with equal
// args are one.
type queuedArgs struct {
	Kind      string   `json:"kind"`
	Work      string   `json:"work,omitempty"`
	Actor     string   `json:"actor,omitempty"`
	Text      string   `json:"text,omitempty"`
	Card      string   `json:"card,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	Helped    []string `json:"helped,omitempty"`
	Noise     []string `json:"noise,omitempty"`
	IDs       []string `json:"ids,omitempty"`
	CoveredBy []string `json:"covered_by,omitempty"`
}

// queued is one request, with every field resolved when it was born: whoever
// applies it has neither its environment nor its worktree.
type queued struct {
	Code    string `json:"code"`
	Session string `json:"session,omitempty"`
	queuedArgs
	By         string              `json:"recorded_by"`
	EventActor string              `json:"event_actor"`
	Origin     map[string]string   `json:"origin,omitempty"`
	Contexts   map[string][]string `json:"contexts,omitempty"`
	At         time.Time           `json:"at"`
	Branch     string              `json:"branch"`
	AsUser     bool                `json:"commit_as_user,omitempty"`
	Birth      string              `json:"birth,omitempty"`      // the remote branch's commit then
	Aside      string              `json:"aside,omitempty"`      // why it was set aside
	Tries      int                 `json:"tries,omitempty"`      // tries so far
	LastError  string              `json:"last_error,omitempty"` // of the last try that failed from outside
	file       string
}

// queueDir holds the requests of the project whose clone is repoDir, beside it
// in the cache.
func queueDir(repoDir string) string { return filepath.Join(filepath.Dir(repoDir), "queue") }

// isDir reports whether path is a directory; a stat that fails says yes, so a
// queue that cannot be read is not taken for an empty one.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err != nil || info.IsDir()
}

// queueLock opens the lock file name of the queue; closing it releases the
// lock taken on it.
func queueLock(repoDir, name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(filepath.Dir(repoDir), name), os.O_CREATE|os.O_RDWR, 0o600)
}

// readQueue is every request, in the order they arrived. A file that cannot be
// read or parsed is listed as set aside under the code of its name; nothing is
// written to it, so one that opens again is a request again.
func readQueue(repoDir string) ([]queued, error) {
	entries, err := os.ReadDir(queueDir(repoDir))
	if errors.Is(err, os.ErrNotExist) || err != nil && !isDir(queueDir(repoDir)) {
		return nil, nil // no queue, or a file in its place: nothing was stored
	}
	if err != nil {
		return nil, err
	}
	var out []queued
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue // a request still being written
		}
		file := filepath.Join(queueDir(repoDir), e.Name())
		var r queued
		data, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			continue // applied meanwhile
		}
		if err == nil {
			err = json.Unmarshal(data, &r)
		}
		if err != nil {
			_, code, _ := strings.Cut(name, "-")
			r = queued{Code: code, Aside: "unreadable: " + err.Error()}
		}
		r.file = file
		out = append(out, r)
	}
	return out, nil
}

// saveRequest writes r at r.file whole or not at all, for its owner only.
func saveRequest(r queued) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(r.file), ".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), r.file); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}

// enqueue resolves what r needs of this process and worktree, stores it and
// returns its code; an equal request of the same session still waiting returns
// that one's. A lock of its own makes the search and the write one step, and
// gives the order.
func enqueue(repoDir, projDir string, r queued, now time.Time) (string, error) {
	g, err := ProjectGit(projDir)
	if err != nil {
		return "", err
	}
	// Refused now, as on the spot: the request would never apply.
	if err := gitback.CheckBranch(repoDir, g.Branch()); err != nil {
		return "", err
	}
	birth, err := gitback.TrackingHeadSHA(repoDir)
	if err != nil && !errors.Is(err, gitback.ErrNoCommits) {
		return "", err
	}
	r.Session, r.By, r.EventActor, r.Origin = CurrentSession(), recorder(), EventActor(), store.Origin()
	r.At, r.Branch, r.Birth = now.UTC(), g.Branch(), birth
	r.AsUser = CommitAs(project.Config{Git: g}) == gitback.AsUser
	if r.Kind == queuedLog && r.Actor == "" {
		r.Actor = r.By
	}
	if err := os.MkdirAll(queueDir(repoDir), 0o700); err != nil {
		return "", err
	}
	unlock, err := lockQueueFiles(repoDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	return addRequest(repoDir, r)
}

// lockQueueFiles takes the lock under which a request is added, put back or
// removed by whoever asked; unlock releases it. It is held for one file's
// read and write, never while the queue is applied.
func lockQueueFiles(repoDir string) (unlock func(), err error) {
	lock, err := queueLock(repoDir, "queue.add.lock")
	if err != nil {
		return nil, err
	}
	if err := oslock.Lock(lock); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}

// addRequest is enqueue under its lock.
func addRequest(repoDir string, r queued) (string, error) {
	all, err := readQueue(repoDir)
	if err != nil {
		return "", err
	}
	args, err := json.Marshal(r.queuedArgs)
	if err != nil {
		return "", err
	}
	seq, same := 0, ""
	for _, q := range all {
		n, _, _ := strings.Cut(filepath.Base(q.file), "-")
		if i, err := strconv.Atoi(n); err == nil {
			seq = max(seq, i)
		}
		if r.Session == "" || q.Aside != "" || q.Session != r.Session {
			continue
		}
		other, err := json.Marshal(q.queuedArgs)
		switch {
		case err == nil && bytes.Equal(args, other):
			same = q.Code
		case r.Kind != queuedLog && supersedes(q, r):
			same = "" // said again after it, r is what must stand
		}
	}
	if same != "" {
		return same, nil
	}
	if err := skipWaits(all, r); err != nil {
		return "", err
	}
	b := make([]byte, 4)
	rand.Read(b) // never fails per crypto/rand docs
	r.Code = "q-" + hex.EncodeToString(b)
	r.file = filepath.Join(queueDir(repoDir), fmt.Sprintf("%012d-%s.json", seq+1, r.Code))
	return r.Code, saveRequest(r)
}

// supersedes reports whether q says something else about what r is about.
func supersedes(q, r queued) bool {
	targets := r.says().targets
	return q.Kind == r.Kind && slices.ContainsFunc(q.says().targets, func(id string) bool { return slices.Contains(targets, id) })
}

// skipWaits refuses a skip of a card another request already skips: applied, it
// would only be set aside as done, a warning nobody needs.
func skipWaits(all []queued, r queued) error {
	if r.Kind != queuedSkip {
		return nil
	}
	for _, q := range all {
		if q.Kind != queuedSkip || q.Aside != "" {
			continue
		}
		for _, id := range r.IDs {
			if slices.Contains(q.IDs, id) {
				return fmt.Errorf("%w: %s (%s, 'cerne queue' shows it)", ErrSkipQueued, id, q.Code)
			}
		}
	}
	return nil
}

// checkRefusal is the local copy's rules saying no, apart from a request that
// could not be checked or stored.
type checkRefusal struct{ error }

func (r checkRefusal) Unwrap() error { return r.error }

func refused(err error) error {
	if systemError(err) {
		return err
	}
	return checkRefusal{err}
}

// IsCheckRefusal reports whether an Enqueue failed on a rule of the backend.
func IsCheckRefusal(err error) bool {
	var r checkRefusal
	return errors.As(err, &r)
}

// EnqueueWorkLog checks an entry of the work log as AppendWorkLog does, on the
// local copy, and queues it. A correction is never queued: it names a number.
func EnqueueWorkLog(repoDir, projDir, work, actor, text string, now time.Time) (string, error) {
	work, actor, text, err := cleanLog(work, actor, text)
	if err != nil {
		return "", refused(err)
	}
	if err := checkLogWork(repoDir, work); err != nil {
		return "", refused(err)
	}
	return enqueue(repoDir, projDir, queued{queuedArgs: queuedArgs{Kind: queuedLog, Work: work, Actor: actor, Text: text}}, now)
}

// EnqueueNoteFeedback queues a card's answer about its notes, with the contexts
// this machine's delivery log shows each in.
func EnqueueNoteFeedback(repoDir, projDir, cacheDir, id string, helped, noise []string, now time.Time) (string, error) {
	id = domain.CanonicalID(id)
	helped, noise = canonicalNotes(helped), canonicalNotes(noise)
	contexts, err := citedContexts(repoDir, cacheDir, id, helped, noise)
	if err != nil {
		return "", refused(err)
	}
	args := queuedArgs{Kind: queuedFeedback, Card: id, Helped: helped, Noise: noise}
	return enqueue(repoDir, projDir, queued{queuedArgs: args, Contexts: contexts}, now)
}

// EnqueueLearningsSkip queues a triage that keeps nothing.
func EnqueueLearningsSkip(repoDir, projDir string, ids []string, reason string, coveredBy []string, now time.Time) (string, error) {
	args := queuedArgs{Kind: queuedSkip, IDs: canonicalIDs(ids), CoveredBy: canonicalIDs(coveredBy), Reason: reason}
	if err := checkSkips(repoDir, args.IDs, args.CoveredBy); err != nil {
		return "", refused(err)
	}
	return enqueue(repoDir, projDir, queued{queuedArgs: args}, now)
}
