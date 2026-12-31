package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// What the commands show and ask of the queue (F-0806).

// QueuedRequest is one request as 'cerne queue' and 'cerne next' show it.
type QueuedRequest struct {
	Code  string    `json:"code"`
	What  string    `json:"what"`
	Text  string    `json:"text,omitempty"`
	At    time.Time `json:"at,omitzero"`
	Aside string    `json:"set_aside,omitempty"` // why; "" while it waits
	// Tries is how many times it was tried; LastError, why the last one that
	// failed from outside did.
	Tries     int    `json:"tries,omitempty"`
	LastError string `json:"last_error,omitempty"`
	// Kind (worklog, feedback, skip, feedback+skip) and Targets, the ids it writes on, let a
	// screen say What in the reader's language.
	Kind    string   `json:"kind,omitempty"`
	Targets []string `json:"targets,omitempty"`
	Helped  []string `json:"helped,omitempty"`
	Noise   []string `json:"noise,omitempty"`
	Reason  string   `json:"reason,omitempty"` // why a combined answer skips the learnings
}

// QueuedRequests lists the queue of the clone at repoDir, in the order of arrival.
func QueuedRequests(repoDir string) ([]QueuedRequest, error) {
	all, err := readQueue(repoDir)
	var out []QueuedRequest
	for _, r := range all {
		s := r.says()
		out = append(out, QueuedRequest{Code: r.Code, What: s.what, Text: s.text, At: r.At, Aside: r.Aside,
			Kind: r.Kind, Targets: s.targets, Helped: r.Helped, Noise: r.Noise, Tries: r.Tries, LastError: r.LastError, Reason: s.reason})
	}
	return out, err
}

func orDash(ids []string) string {
	if len(ids) == 0 {
		return "-"
	}
	return strings.Join(ids, ",")
}

// QueueDue reports whether a call should open the queue's process: something
// waits and no try failed within the last minute. An empty queue costs one
// listing.
func QueueDue(repoDir string, now time.Time) bool {
	n, err := waiting(repoDir)
	return err == nil && n > 0 && !failedLately(repoDir, now)
}

// waitingRequests is the requests still to be applied; an unreadable queue is
// none, since what asks only avoids asking twice.
func waitingRequests(repoDir string) []queued {
	all, err := readQueue(repoDir)
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(all, func(r queued) bool { return r.Aside != "" })
}

// QueuedLogText is the entries of work's log still in the queue, one line each.
func QueuedLogText(repoDir, work string) string {
	var lines []string
	for _, r := range waitingRequests(repoDir) {
		if r.Kind != queuedLog || r.Work != work {
			continue
		}
		who := r.Actor
		if r.By != r.Actor {
			who += " (recorded by " + r.By + ")"
		}
		lines = append(lines, fmt.Sprintf("queued %s  %s  %s  %s", r.Code, LogTime(r.At.Format(time.RFC3339)), who, r.Text))
	}
	return strings.Join(lines, "\n")
}

// triageWithQueue is triageEvents with the skips that wait counted as done, so
// they are not asked for again (F-0806).
func triageWithQueue(repoDir string, events []domain.Event) (done, skipped map[string]time.Time) {
	done, skipped = triageEvents(events)
	for _, r := range waitingRequests(repoDir) {
		for _, id := range r.skippedIDs() {
			if r.At.After(skipped[id]) {
				skipped[id] = r.At
			}
		}
	}
	return done, skipped
}

// ErrStillQueued is ApplyNow's answer when the request could not be written
// now: it is stored all the same, and sending it again would write it twice.
var ErrStillQueued = errors.New("the request is stored and waits in the queue; do not send it again, a later cerne call tries it")

// ApplyNow applies the queue for the request code, already stored, after
// whoever is at it: the error says that it is still waiting, or why the backend
// refused it.
func ApplyNow(repoDir, code string) error {
	held, err := applyStored(repoDir, code)
	if held != nil {
		return fmt.Errorf("%w ('cerne queue' lists it): %w", ErrStillQueued, held)
	}
	return err
}

// ApplyRepeat is ApplyNow for a write on the spot that repeats the request
// code: one that cannot be applied fails as such a write does.
func ApplyRepeat(repoDir, code string) error {
	held, err := applyStored(repoDir, code)
	if held != nil {
		return heldWrite(repoDir, held)
	}
	return err
}

// applyStored drains the queue for the request code: held is why it still
// waits, err why it will not be written.
func applyStored(repoDir, code string) (held, err error) {
	_, failed := ownQueue(repoDir, true)
	refreshIndex(repoDir, true) // no write follows this drain
	r, err := queuedByCode(repoDir, code)
	switch {
	case errors.Is(err, errNoQueued):
		return nil, nil // written, whatever became of the ones behind it
	case err != nil:
		return nil, err
	case r.Aside != "":
		return nil, fmt.Errorf("%w: %s ('cerne queue' shows it): %s", errQueuedRefused, code, r.Aside)
	}
	if failed == nil { // put back since the drain
		failed = errQueueBusy
	}
	return failed, nil
}
