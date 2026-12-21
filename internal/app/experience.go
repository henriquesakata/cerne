package app

import (
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// ExperienceText is the experience document of a delivered card: everything its
// Precedent holds, texts whole, "" when nothing was measured (F-0697). It is
// the text the search index holds, never stored in the backend.
func ExperienceText(p Precedent) string {
	if p.Rework == nil && p.Critic == nil && p.Rounds == nil && p.CerneFailures == nil && len(p.Notes) == 0 {
		return ""
	}
	return p.render(0)
}

func init() {
	index.Experience = func(repoDir string) func(store.Feature) string {
		events, err := store.ReadEvents(repoDir)
		if err != nil { // fail open: no events, no experiences
			return func(store.Feature) string { return "" }
		}
		facts, notes := newEventFacts(events), activeNotes(repoDir)
		return func(f store.Feature) string {
			p, err := precedentIn(repoDir, f.ID, facts, notes)
			if err != nil { // a card that cannot be read has no experience
				return ""
			}
			return ExperienceText(p)
		}
	}
}

// eventEntityIDs are the entities of the events appended to the log between
// the commits old and head: the log is append-only NDJSON, so an event a card's
// experience is made of (a critic pass) changes no file of the card (F-0697).
// Fail open: an unreadable file contributes nothing and the index keeps what
// the paths named.
func eventEntityIDs(repoDir, old, head string, changed []string) []string {
	var ids []string
	for _, p := range changed {
		if !strings.HasPrefix(p, "events/") || !strings.HasSuffix(p, ".ndjson") {
			continue
		}
		before, _, _ := gitback.FileBlobAt(repoDir, old, p)
		after, ok, err := gitback.FileBlobAt(repoDir, head, p)
		if err != nil || !ok {
			continue
		}
		seen := map[string]bool{}
		for _, l := range strings.Split(string(before), "\n") {
			seen[l] = true
		}
		for _, l := range strings.Split(string(after), "\n") {
			if l = strings.TrimSpace(l); l == "" || seen[l] {
				continue
			}
			if ev, err := domain.UnmarshalNDJSON([]byte(l)); err == nil && domain.IsFeatureID(ev.EntityID) {
				ids = append(ids, ev.EntityID)
			}
		}
	}
	return ids
}
