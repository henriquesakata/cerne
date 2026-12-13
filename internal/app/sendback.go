package app

import (
	"strconv"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// sendBack returns a Ready card to development inside the caller's critical
// section, after the delivered doc was archived as revision rev: the same move
// as `feature revert` from implemented, with the reason, doc and rev on the
// feature.reverted event, so the write and the return land in one commit
// (F-0612). f is updated in place.
func sendBack(repoDir string, f *store.Feature, reason, doc string, rev int) error {
	f.State = domain.StateInDevelopment
	f.UpdatedAt = time.Now().UTC()
	f.HeldRisk = nil // the next complete measures again (F-0521)
	if err := store.SaveFeature(repoDir, *f); err != nil {
		return err
	}
	return store.AppendEvent(repoDir, domain.NewEvent(f.ID, eventTypes[domain.ActionRevert],
		map[string]string{"reason": reason, "doc": doc, "rev": strconv.Itoa(rev)}, EventActor()))
}

// notifySentBack tells the other sessions of the card it went back to
// development (F-0504); a failure is a warning line, never an error.
func notifySentBack(repoDir, projDir, id string) []string {
	if err := notifyCardSessions(repoDir, projDir, id, domain.StateImplemented, domain.StateInDevelopment, time.Now().UTC()); err != nil {
		return []string{"warning: card notice: " + err.Error()}
	}
	return nil
}
