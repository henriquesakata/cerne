package app

import (
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// continuingFor is how long a journal entry says its session is still on the
// work.
const continuingFor = 2 * time.Hour

// SessionContinues reports that the session that recorded h is still on w
// (B-0205): w is active and the newest journal entry that session wrote in it is
// later than h and less than continuingFor old. Not the liveness signal, which
// does not say on what work. A handoff or entry with no session, and a journal
// that cannot be read, say false.
func SessionContinues(repoDir string, w store.Work, h store.Handoff, now time.Time) bool {
	giver := sessionHexRe.FindString(h.FromSession)
	if w.State != domain.WorkActive || giver == "" {
		return false
	}
	log, err := store.LoadLog(repoDir, w.ID)
	if err != nil {
		return false
	}
	var newest time.Time
	for _, e := range log {
		if at, err := time.Parse(time.RFC3339, e.UTC); err == nil && e.RecordedBy == agentActorPrefix+"session-"+giver && at.After(newest) {
			newest = at
		}
	}
	return newest.After(h.CreatedAt) && now.Sub(newest) < continuingFor
}
