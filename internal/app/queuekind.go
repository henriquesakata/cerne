package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const unknownWhat = "unknown request"

var errQueuedKind = errors.New("this cerne does not know the kind of the queued request")

// kindSays is everything a request's kind says about it, in one place: a new
// kind is one case of says.
type kindSays struct {
	what    string   // in a few words, what it writes
	targets []string // the ids it writes on
	writes  []string // what it writes on each: two that share one supersede
	text    string   // what it carries, which a drop discards
	reason  string   // of the skip inside a combined answer, which text also holds
	// mutate writes it into the clone, under the rules of the command it came
	// from, and returns the commit message.
	mutate func(repoDir string) (string, error)
}

func (r queued) says() kindSays {
	switch r.Kind {
	case queuedLog:
		return kindSays{what: "work log on " + r.Work, targets: []string{r.Work}, writes: []string{"log"}, text: r.Text, mutate: r.writeLog}
	case queuedFeedback:
		return kindSays{what: "note feedback on " + r.Card, targets: []string{r.Card}, writes: []string{"feedback"}, text: r.notesText(), mutate: r.writeFeedback}
	case queuedSkip:
		return kindSays{what: "learnings skip of " + strings.Join(r.IDs, ", "), targets: r.IDs, writes: []string{"triage"}, text: r.Reason, mutate: r.writeSkip}
	case queuedFeedbackSkip:
		return kindSays{what: "note feedback and learnings skip on " + r.Card, targets: []string{r.Card}, writes: []string{"feedback", "triage"},
			text: r.notesText() + "; " + r.Reason, reason: r.Reason, mutate: r.writeAnswers}
	}
	return kindSays{what: unknownWhat, mutate: func(string) (string, error) { return "", fmt.Errorf("%w: %q", errQueuedKind, r.Kind) }}
}

func (r queued) writeLog(repoDir string) (string, error) {
	e := store.LogEntry{UTC: r.At.Format(time.RFC3339), Actor: r.Actor, RecordedBy: r.By, Text: r.Text}
	return saveLogEntry(repoDir, r.Work, &e)
}

func (r queued) writeFeedback(repoDir string) (string, error) {
	if err := checkFeedbackCard(repoDir, r.Card); err != nil {
		return "", err
	}
	ev, err := feedbackEvent(r.Card, r.Helped, r.Noise, r.Star, r.Contexts, r.EventActor, r.At)
	if err != nil {
		return "", err
	}
	return "cerne: note feedback on " + r.Card, r.appendEvent(repoDir, ev)
}

// notesText is the answer about the notes a request carries.
func (r queued) notesText() string {
	text := "helped " + orDash(r.Helped)
	if len(r.Star) > 0 {
		text += "; star " + orDash(r.Star)
	}
	return text + "; noise " + orDash(r.Noise)
}

// writeAnswers writes a card's two answers, checking both before either.
func (r queued) writeAnswers(repoDir string) (string, error) {
	if err := checkFeedbackCard(repoDir, r.Card); err != nil {
		return "", err
	}
	if err := checkAnswerSkip(repoDir, r.Card); err != nil {
		return "", err
	}
	a := cardAnswer{id: r.Card, helped: r.Helped, noise: r.Noise, star: r.Star, skip: r.Reason, contexts: r.Contexts, actor: r.EventActor, at: r.At}
	return a.message(), a.record(func(ev domain.Event) error { return r.appendEvent(repoDir, ev) })
}

func (r queued) writeSkip(repoDir string) (string, error) {
	if err := checkSkips(repoDir, r.IDs, r.CoveredBy); err != nil {
		return "", err
	}
	for _, ev := range skipEvents(r.IDs, r.CoveredBy, r.Reason, r.EventActor, r.At) {
		if err := r.appendEvent(repoDir, ev); err != nil {
			return "", err
		}
	}
	return skipMessage(r.IDs), nil
}
