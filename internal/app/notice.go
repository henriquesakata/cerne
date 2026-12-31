package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
)

// Card notices (F-0504): when a human moves a card, every session that worked
// on it hears so at its next contact point, with no `cerne feature wait`
// running. One file per session, its own format: an older release
// binary the hooks run never reads it (N-0134).
//
// ponytail: the file of a session that never comes back stays; a cleanup
// sweep on write when the notices dir grows.

const noticesDir = "notices"

// noticeActions are the moves someone else makes on a card that change what
// its agent does next; start and complete are the agent's own.
var noticeActions = map[domain.Action]bool{
	domain.ActionApprove:   true,
	domain.ActionAccept:    true,
	domain.ActionReject:    true,
	domain.ActionRevert:    true,
	domain.ActionSupersede: true,
}

// notice is one line of <cache>/notices/<session>.ndjson.
type notice struct {
	Entity string    `json:"entity"`
	Line   string    `json:"line"`
	At     time.Time `json:"at"`
}

func noticePath(cacheDir, sess string) string {
	return filepath.Join(cacheDir, noticesDir, sess+".ndjson")
}

// appendNotice adds n to session sess's file. One Write of the whole line
// keeps concurrent appends from interleaving.
func appendNotice(cacheDir, sess string, n notice) error {
	if err := safeSessionID(sess); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, noticesDir), 0o755); err != nil {
		return err
	}
	line, err := json.Marshal(n)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(noticePath(cacheDir, sess), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// noticeTTL bounds a card notice's life: an older one is dropped unshown.
const noticeTTL = 24 * time.Hour

// TakeNotices is session sess's pending notices as one block, deleted as they
// are read, or "" — none, an unsafe id, any error (a hook is fail-open,
// N-0021). The file is renamed away first, so two contact points at once show
// each notice once, and a notice written meanwhile lands in a new file for the
// next contact. A notice older than noticeTTL is dropped unseen.
func TakeNotices(cacheDir, sess string, now time.Time) string {
	render, settle := PendingNotices(cacheDir, sess, now)
	out := render(math.MaxInt)
	settle()
	return out
}

// PendingNotices is TakeNotices for a text with a limit (B-0190): render is the
// block in at most room characters, what does not fit counted, and settle gives
// the file back what the last render left out. Call settle once, after it.
//
// ponytail: a process killed between the two loses what was to be held; the
// card states are still told by 'cerne next'.
func PendingNotices(cacheDir, sess string, now time.Time) (render func(room int) string, settle func()) {
	var pending, held []notice
	render = func(room int) string {
		var out string
		out, held = noticeBlock(pending, room)
		return out
	}
	settle = func() {
		for _, n := range held {
			_ = appendNotice(cacheDir, sess, n) // fail-open: 'cerne next' still tells the state
		}
	}
	pending = takePending(cacheDir, sess, now)
	return render, settle
}

// takePending empties the notice file of the session into what is still news.
func takePending(cacheDir, sess string, now time.Time) []notice {
	if safeSessionID(sess) != nil {
		return nil
	}
	src := noticePath(cacheDir, sess)
	if _, err := os.Stat(src); err != nil {
		return nil // hot path: nothing pending
	}
	tmp, err := os.CreateTemp(filepath.Dir(src), sess+".taking-*")
	if err != nil {
		return nil
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	if os.Rename(src, tmp.Name()) != nil {
		return nil // another contact point took it
	}
	data, err := os.ReadFile(tmp.Name())
	if err != nil {
		return nil
	}
	var pending []notice
	for _, raw := range bytes.Split(data, []byte("\n")) {
		var n notice
		if json.Unmarshal(raw, &n) != nil || now.Sub(n.At) > noticeTTL {
			continue
		}
		pending = append(pending, n)
	}
	return pending
}

// noticeBlock is pending as text in at most room characters, and the ones it
// left out.
func noticeBlock(pending []notice, room int) (string, []notice) {
	if len(pending) == 0 {
		return "", nil
	}
	const head = "cerne: card state changed since this session last looked:\n"
	for shown := len(pending); ; shown-- {
		out := head
		for _, n := range pending[:shown] {
			out += "- " + n.Line + "\n"
		}
		if held := len(pending) - shown; held > 0 {
			line := fmt.Sprintf("%d card change(s) held for your next prompt: cerne next\n", held)
			if shown == 0 { // the count alone needs no heading
				out = "cerne: " + line
			} else {
				out += "- " + line
			}
		}
		if shown == 0 || utf8.RuneCountInString(out) <= room {
			return out, pending[shown:]
		}
	}
}

// notifyCardSessions leaves card id's move from → to in the notice file of
// every session that worked on it (EntitySessions, the card page's Agents
// panel), except the one making the move. A project with no .cernerc or no
// project id is a silent no-op, as for the webhook.
//
// ponytail: the actor's session is $CERNE_SESSION, so a `cerne ui` an agent
// launched from its shell skips that agent; launch the UI from a terminal.
func notifyCardSessions(repoDir, projDir, id string, from, to domain.FeatureState, now time.Time) error {
	cfg, _, err := project.LoadConfig(projDir)
	if err != nil || cfg.ProjectID == "" {
		return nil
	}
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return err
	}
	sessions, err := EntitySessions(cacheDir, repoDir, id, nil, nil)
	if err != nil {
		return err
	}
	actor := CurrentSession() // F-0525: also recognizes CURSOR_CONVERSATION_ID
	n := notice{Entity: id, At: now, Line: id + ": " + string(from) + " → " + string(to) +
		" by " + EventActor() + " at " + now.Format(time.RFC3339) + NextStepTail(repoDir, projDir, id)}
	var errs []error
	for _, s := range sessions {
		if s.Session != actor {
			errs = append(errs, appendNotice(cacheDir, s.Session, n))
		}
	}
	return errors.Join(errs...)
}
