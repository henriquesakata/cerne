package lint

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// IsLearningNote reports whether n records a learning of a concluded feature
// (F-0552): it was created after the feature's latest completion, or the
// feature's result cites its id in the learnings section. A zero completedAt
// (no completion event, imported history) leaves only the citation. touched is
// the latest errata of the note or link of it to the feature (NoteTouches): one
// after the conclusion is the triage too (F-0656).
func IsLearningNote(n store.Note, completedAt time.Time, result string, touched time.Time) bool {
	return afterConclusion(n, completedAt, touched) || slices.Contains(learnedNotes([]byte(result)), n.ID)
}

func afterConclusion(n store.Note, completedAt, touched time.Time) bool {
	return !completedAt.IsZero() && (n.CreatedAt.After(completedAt) || touched.After(completedAt))
}

// NoteTouches gives, per (note, feature), the latest of the note's errata and of
// its links whose informs cites the feature (F-0656). Zero when there is none.
func NoteTouches(events []domain.Event) func(noteID, featureID string) time.Time {
	errata := map[string]time.Time{}
	linked := map[[2]string]time.Time{}
	for _, ev := range events {
		switch ev.Type {
		case "errata.added":
			if ev.At.After(errata[ev.EntityID]) {
				errata[ev.EntityID] = ev.At
			}
		case "note.linked":
			for _, id := range strings.Split(ev.Payload["informs"], ",") {
				k := [2]string{ev.EntityID, domain.CanonicalID(strings.TrimSpace(id))}
				if ev.At.After(linked[k]) {
					linked[k] = ev.At
				}
			}
		}
	}
	return func(noteID, featureID string) time.Time {
		if l := linked[[2]string{noteID, featureID}]; l.After(errata[noteID]) {
			return l
		}
		return errata[noteID]
	}
}

// learningOfConcluded reports a note whose every target is an implemented or
// done feature and which is a learning note of each one (F-0552): the note is
// the triage of that work, not a leftover of it.
func learningOfConcluded(n store.Note, state map[string]domain.FeatureState, completedAt map[string]time.Time, learned func(featureID string) []string, touches func(noteID, featureID string) time.Time) bool {
	for _, id := range n.Informs {
		if s := state[id]; s != domain.StateImplemented && s != domain.StateDone {
			return false
		}
		if !afterConclusion(n, completedAt[id], touches(n.ID, id)) && !slices.Contains(learned(id), n.ID) {
			return false
		}
	}
	return true
}

// containsWord finds id in s with no letter, digit or underscore on either side
// (regexp's \b is ASCII-only, so a pt-BR letter next to the id would slip by).
func containsWord(s, id string) bool {
	isWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	s = domain.WithoutBaseIDs(s)
	for from := 0; ; {
		i := strings.Index(s[from:], id)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(id)
		pre, post := true, true
		if i > 0 {
			r := []rune(s[:i])
			pre = !isWord(r[len(r)-1])
		}
		if end < len(s) {
			post = !isWord([]rune(s[end:])[0])
		}
		if pre && post {
			return true
		}
		from = i + 1
	}
}
