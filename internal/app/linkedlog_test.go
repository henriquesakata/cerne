package app

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0765 crit. 7, 8: in every reader of the delivery log, a base's note is not
// the project's note of the same number.
func TestLinkedDeliveriesStayApart(t *testing.T) {
	cache, at := t.TempDir(), time.Now().Add(-time.Hour)
	RecordNoteUse(cache, "N-0009", "s0", at.Add(-time.Minute))
	RecordPackDeliveries(cache, at, "F-0001", "s1", []string{"plat:N-0001", "N-0001"}, nil)
	RecordPackDeliveries(cache, at, "F-0001", "s2", []string{"plat:N-0001"}, nil)
	RecordNoteUse(cache, "plat:N-0001", "s1", at.Add(time.Minute))

	stats := NoteDeliveries(cache)
	if own, base := stats["N-0001"], stats["plat:N-0001"]; own.Count != 1 || own.Used != 0 || base.Count != 2 || base.Used != 1 {
		t.Errorf("deliveries: own %+v, base %+v", own, base)
	}
	// The stats ranking is of the project's notes, which it titles.
	top, total := deliveredSince(cache, at.Add(-time.Hour), []store.Note{{ID: "N-0001", Title: "Own"}})
	if len(top) != 1 || top[0] != (NoteCount{"N-0001", "Own", 1, 0}) || total.MeasuredDeliveries != 1 || total.MeasuredUsed != 0 {
		t.Errorf("stats: %+v %+v", top, total)
	}
}

// F-0765 crit. 8: a card that answered only about a base's notes is not in the
// project's series of answers.
func TestLinkedAnswersStayOutOfTheWeeks(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	answer := func(card, helped, noise string, at time.Time) domain.Event {
		ev := domain.NewEvent(card, eventNoteFeedback, map[string]string{"helped": helped, "noise": noise}, "agent")
		ev.At = at
		return ev
	}
	weeks, first := weekAnswers([]domain.Event{
		answer("F-0001", "plat:N-0001", "", at.AddDate(0, 0, -30)),
		answer("F-0002", "plat:N-0001", "plat:N-0002", at),
		answer("F-0003", "plat:N-0001", "N-0002", at),
	})
	if got := weeks[monday(at)]; len(weeks) != 1 || got == nil || *got != (NotesAnswers{Cards: 1, Noise: 1, NoiseNotes: 1}) || first != monday(at).Format(time.DateOnly) {
		t.Errorf("weeks = %v %+v, first %s", weeks, got, first)
	}
}

// RecordPackDeliveries logs lines of the task package with no row.
func RecordPackDeliveries(cacheDir string, now time.Time, target, sess string, ids []string, contexts map[string]string) {
	RecordRowDeliveries(cacheDir, now, DeliveryContext, target, sess, ids, contexts, nil, true)
}
