package app

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// startedSessions maps each work to the session its work.started recorded
// (F-0642); a work with no recorded session is absent.
func startedSessions(repoDir string) (map[string]string, error) {
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, ev := range events {
		if ev.Type == "work.started" && ev.Payload["session"] != "" {
			out[ev.EntityID] = ev.Payload["session"]
		}
	}
	return out, nil
}

// StartedSession is the session that opened workID: the `session` of its
// work.started, "" when the event carries none (a work from before F-0642, or
// one opened in a shell with no session).
func StartedSession(repoDir, workID string) (string, error) {
	m, err := startedSessions(repoDir)
	return m[workID], err
}

// SessionWorks lists the active works that session sess opened from since on.
// It is the ownership proof of the bind hook when the output of a `work
// start` never reached it (F-0642).
func SessionWorks(repoDir, sess string, since time.Time) ([]store.Work, error) {
	if sess == "" {
		return nil, nil
	}
	m, err := startedSessions(repoDir)
	if err != nil {
		return nil, err
	}
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(works, func(w store.Work) bool {
		return w.State != domain.WorkActive || m[w.ID] != sess || w.CreatedAt.Before(since)
	}), nil
}

// UnclaimedRecent lists the active works that one of this machine's actors
// created from since on and that no session of this machine has bound — the
// orphan a lost output leaves behind (F-0642). A work recorded to a session
// other than sess is that session's: it is no orphan of this call.
func UnclaimedRecent(cacheDir, repoDir, sess string, since time.Time) ([]string, error) {
	owners, err := startedSessions(repoDir)
	if err != nil {
		return nil, err
	}
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		return nil, err
	}
	bound := map[string]bool{}
	for _, id := range sessionBindingsIn(cacheDir) {
		bound[id] = true
	}
	mine := myActors()
	var ids []string
	for _, w := range works {
		if w.State == domain.WorkActive && !w.CreatedAt.Before(since) && slices.Contains(mine, w.Actor) && !bound[w.ID] && (owners[w.ID] == "" || owners[w.ID] == sess) {
			ids = append(ids, w.ID)
		}
	}
	return ids, nil
}

// adoptable is the work a repeated `work start` adopts instead of refusing:
// the only live match of title is an active work that this very session
// opened and no other session holds (F-0642). Everything else — another
// session's work, one with no recorded session, a second live match — is the
// guard's to refuse.
func adoptable(repoDir, title string, refs []string, sess string) (store.Work, bool, error) {
	if sess == "" {
		return store.Work{}, false, nil
	}
	m, err := FindSimilar(repoDir, title)
	if err != nil {
		return store.Work{}, false, err
	}
	m.Live = slices.DeleteFunc(m.Live, func(s SimilarMatch) bool {
		return slices.ContainsFunc(refs, func(id string) bool { return strings.EqualFold(id, s.ID) })
	})
	if len(m.Live) != 1 || !strings.HasPrefix(m.Live[0].ID, "W-") {
		return store.Work{}, false, nil
	}
	id := m.Live[0].ID
	if owner, err := StartedSession(repoDir, id); err != nil || owner != sess {
		return store.Work{}, false, err
	}
	if boundElsewhere(sessionBindingsIn(filepath.Dir(repoDir)), id, sess) {
		return store.Work{}, false, nil
	}
	w, err := store.LoadWork(repoDir, id)
	return w, err == nil, err
}

// BoundToOtherSession reports whether a session other than sess holds the
// binding of work id (a subagent of sess does not count; F-0376).
func BoundToOtherSession(cacheDir, id, sess string) bool {
	return boundElsewhere(sessionBindingsIn(cacheDir), id, sess)
}

// BoundAnywhere reports whether any key — a session's, a subagent's — holds
// the binding of work id: the work is no orphan (F-0642).
func BoundAnywhere(cacheDir, id string) bool {
	return boundAnywhere(sessionBindingsIn(cacheDir), id)
}
