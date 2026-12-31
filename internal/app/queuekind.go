package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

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
	// mutate writes it into the clone, under the rules of the command it came
	// from, and returns the commit message.
	mutate func(repoDir string) (string, error)
}

func (r queued) says() kindSays {
	switch r.Kind {
	case queuedLog:
		return kindSays{"work log on " + r.Work, []string{r.Work}, []string{"log"}, r.Text, r.writeLog}
	case queuedFeedback:
		return kindSays{"note feedback on " + r.Card, []string{r.Card}, []string{"feedback"}, "helped " + orDash(r.Helped) + "; noise " + orDash(r.Noise), r.writeFeedback}
	case queuedSkip:
		return kindSays{"learnings skip of " + strings.Join(r.IDs, ", "), r.IDs, []string{"triage"}, r.Reason, r.writeSkip}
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
	ev, err := feedbackEvent(r.Card, r.Helped, r.Noise, r.Contexts, r.EventActor, r.At)
	if err != nil {
		return "", err
	}
	return "cerne: note feedback on " + r.Card, r.appendEvent(repoDir, ev)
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
