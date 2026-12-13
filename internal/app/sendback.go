package app

import (
	"errors"
	"fmt"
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

// ErrSentBackResultUnchanged refuses a complete of a card sent back for
// changes whose result was not rewritten since: the old result described the
// delivery that did not meet the demand (F-0612). --force does not cross it.
var ErrSentBackResultUnchanged = errors.New("the card was sent back for changes and its result was not rewritten")

// SentBack reports whether f, in development, was sent back from Ready and its
// result not rewritten since: the reason of the last feature.reverted and the
// revision of the delivered spec it archived (0 when the spec did not change).
// A later start or result write ends it. Read-only.
func SentBack(repoDir string, f store.Feature) (reason string, rev int, ok bool) {
	if f.State != domain.StateInDevelopment {
		return "", 0, false
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return "", 0, false
	}
	reverted := -1
	for i, ev := range evs {
		if ev.EntityID != f.ID {
			continue
		}
		switch {
		case ev.Type == eventTypes[domain.ActionRevert]:
			reverted, reason = i, ev.Payload["reason"]
			rev, _ = strconv.Atoi(ev.Payload["rev"])
			if ev.Payload["doc"] != "spec" { // a plan's revision is not the delivered spec
				rev = 0
			}
		case reverted >= 0 && (ev.Type == eventTypes[domain.ActionStart] || ev.Type == "feature.doc_edited" && ev.Payload["doc"] == "result"):
			reverted = -1
		}
	}
	return reason, rev, reverted >= 0
}

// CheckSentBackResult is the complete's gate for a card sent back (F-0612).
func CheckSentBackResult(repoDir string, f store.Feature) error {
	if reason, _, ok := SentBack(repoDir, f); ok {
		return fmt.Errorf("%w: %q — rewrite the result for the new delivery (%s) and push it", ErrSentBackResultUnchanged, reason, "cerne next "+f.ID)
	}
	return nil
}
