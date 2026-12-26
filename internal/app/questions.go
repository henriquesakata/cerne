package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// asked is an entity that keeps questions: a note, a decision or a runbook.
type asked struct {
	kind, state string
	active      bool
	questions   []string
	save        func(questions []string) error
}

func loadAsked(repoDir, id string) (asked, error) {
	now := time.Now().UTC()
	switch prefix, _, _ := strings.Cut(id, "-"); prefix {
	case "D":
		d, err := store.LoadDecision(repoDir, id)
		return asked{"decision", string(d.State), d.State == domain.DecisionActive, d.Questions, func(qs []string) error {
			d.Questions, d.UpdatedAt = qs, now
			return store.SaveDecision(repoDir, d)
		}}, err
	case "RB":
		rb, err := store.LoadRunbook(repoDir, id)
		return asked{"runbook", string(rb.State), rb.State == domain.RunbookActive, rb.Questions, func(qs []string) error {
			rb.Questions, rb.UpdatedAt = qs, now
			return store.SaveRunbook(repoDir, rb)
		}}, err
	default:
		n, err := store.LoadNote(repoDir, id)
		return asked{"note", string(n.State), n.State == domain.NoteActive, n.Questions, func(qs []string) error {
			n.Questions, n.UpdatedAt = qs, now
			return store.SaveNote(repoDir, n)
		}}, err
	}
}

// writeQuestions saves qs on entity id with its event, <kind>.questions.
func writeQuestions(repoDir, id string, e asked, qs []string) error {
	if err := e.save(qs); err != nil {
		return err
	}
	return store.AppendEvent(repoDir, domain.NewEvent(id, e.kind+".questions", map[string]string{"questions": strings.Join(qs, "\n")}, EventActor()))
}

// inheritQuestions gives the active heir the questions of the decision or
// runbook it replaces, after its own and up to QuestionsMax (F-0750), inside
// the caller's commit.
func inheritQuestions(repoDir, heir string, old []string) error {
	e, err := loadAsked(repoDir, heir)
	if err != nil || !e.active {
		return err
	}
	qs := domain.DedupeQuestions(slices.Concat(e.questions, old))
	if qs = qs[:min(len(qs), domain.QuestionsMax)]; slices.Equal(qs, e.questions) {
		return nil
	}
	return writeQuestions(repoDir, heir, e, qs)
}

// SetQuestions replaces the questions of each active note, decision and runbook
// in byID (F-0742, F-0750) in one commit; an empty list clears them. Every
// entity and every question is checked before the first write. It returns the
// ids that changed: none means no commit.
func SetQuestions(repoDir, projDir string, byID map[string][]string) ([]string, error) {
	ids := slices.Sorted(maps.Keys(byID))
	norm := map[string][]string{}
	for _, id := range ids {
		qs, err := domain.NormalizeQuestions(byID[id])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		norm[id] = qs
	}
	var changed []string
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		changed = nil
		loaded := map[string]asked{}
		for _, id := range ids {
			e, err := loadAsked(repoDir, id)
			if errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("%s %s not found in backend: %w", e.kind, id, store.ErrNotFound)
			}
			if err != nil {
				return "", err
			}
			if !e.active {
				return "", fmt.Errorf("%s %s is %s — questions only apply to an active %s", e.kind, id, e.state, e.kind)
			}
			if !slices.Equal(e.questions, norm[id]) {
				loaded[id] = e
				changed = append(changed, id)
			}
		}
		for _, id := range changed {
			if err := writeQuestions(repoDir, id, loaded[id], norm[id]); err != nil {
				return "", err
			}
		}
		if len(changed) > 3 {
			return fmt.Sprintf("cerne: questions on %d %s\n\n%s", len(changed), QuestionedNoun(changed), strings.Join(changed, ", ")), nil
		}
		return fmt.Sprintf("cerne: questions %s", strings.Join(changed, ", ")), nil
	})
	if err != nil && !errors.Is(err, gitback.ErrNothingToCommit) {
		return nil, err
	}
	return changed, nil
}

// QuestionedNoun names a list of ids that keep questions: "notes" when it has
// nothing else.
func QuestionedNoun(ids []string) string {
	if slices.ContainsFunc(ids, func(id string) bool { return !strings.HasPrefix(id, "N-") }) {
		return "entries"
	}
	return "notes"
}
