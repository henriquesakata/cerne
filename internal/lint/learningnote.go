package lint

import (
	"strings"
	"time"
	"unicode"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// IsLearningNote reports whether n records a learning of a concluded feature
// (F-0552): it was created after the feature's latest completion, or the
// feature's result cites its id in the learnings section. A zero completedAt
// (no completion event, imported history) leaves only the citation.
func IsLearningNote(n store.Note, completedAt time.Time, result string) bool {
	if !completedAt.IsZero() && n.CreatedAt.After(completedAt) {
		return true
	}
	for _, it := range restmpl.LearningItems(result) {
		if containsWord(it, n.ID) {
			return true
		}
	}
	return false
}

// learningOfConcluded reports a note whose every target is an implemented or
// done feature and which is a learning note of each one (F-0552): the note is
// the triage of that work, not a leftover of it.
func learningOfConcluded(n store.Note, state map[string]domain.FeatureState, completedAt map[string]time.Time, resultOf func(string) string) bool {
	for _, id := range n.Informs {
		if s := state[id]; s != domain.StateImplemented && s != domain.StateDone {
			return false
		}
		if !IsLearningNote(n, completedAt[id], resultOf(id)) {
			return false
		}
	}
	return true
}

// containsWord finds id in s with no letter, digit or underscore on either side
// (regexp's \b is ASCII-only, so a pt-BR letter next to the id would slip by).
func containsWord(s, id string) bool {
	isWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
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
