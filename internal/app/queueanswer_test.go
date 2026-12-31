package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// answeredCard is a concluded card with learnings and two notes shown to it;
// combined queues both its answers.
func answeredCard(t *testing.T) (repoDir, projDir, origin, card string, combined func(skip string) (string, error)) {
	t.Helper()
	repoDir, projDir, origin = queueWork(t)
	card = cardFixture(t, repoDir)
	for _, id := range []string{"N-0001", "N-0002"} {
		seedInformingNote(t, repoDir, id, nil, domain.NoteActive, ccT0)
	}
	commitBackend(t, repoDir)
	cache := filepath.Dir(repoDir)
	if err := cost.AppendBind(cache, cost.Bind{Session: "s1", Entity: card, Harness: cost.HarnessClaudeCode, TS: ccAt(0)}); err != nil {
		t.Fatal(err)
	}
	deliver(cache, 5, DeliveryContext, card, "s1", "link", "N-0001", "N-0002")
	combined = func(skip string) (string, error) {
		return EnqueueNoteFeedback(repoDir, projDir, cache, card, []string{"N-0001"}, nil, skip, logNow)
	}
	return repoDir, projDir, origin, card, combined
}

func mustCombine(t *testing.T, combined func(string) (string, error)) string {
	t.Helper()
	code, err := combined("only provenance")
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// answerEvents are the events of the two answers on origin, by type.
func answerEvents(t *testing.T, origin string) (feedback, triage []domain.Event) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "look")
	if err := gitback.Clone(origin, dir); err != nil {
		t.Fatal(err)
	}
	all, err := store.ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range all {
		switch ev.Type {
		case eventNoteFeedback:
			feedback = append(feedback, ev)
		case eventLearningsTriaged:
			triage = append(triage, ev)
		}
	}
	return feedback, triage
}

// F-0805 crit. 11: a repeat of a waiting combined answer is found before the
// rules, on a clone that may already hold what the first one wrote.
func TestARepeatedAnswerAlreadyCommittedGetsTheFirstCode(t *testing.T) {
	repoDir, _, _, _, combined := answeredCard(t)
	first := mustCombine(t, combined)
	die(t, repoDir, "before the removal")
	if again, err := combined("only provenance"); err != nil || again != first {
		t.Fatalf("repeat = %q, %v; want %q", again, err, first)
	}
}

// F-0805 crit. 11: a combined answer said again after a later feedback is
// refused whole, before and after the queue is applied, and the refusal says
// how to change the feedback, whose skip is already in.
func TestCombinedAfterALaterFeedbackIsSentAlone(t *testing.T) {
	repoDir, projDir, origin, card, combined := answeredCard(t)
	mustCombine(t, combined)
	alone := func(helped, noise []string) {
		t.Helper()
		if _, err := EnqueueNoteFeedback(repoDir, projDir, filepath.Dir(repoDir), card, helped, noise, "", logNow); err != nil {
			t.Fatal(err)
		}
	}
	refusedWithTheWay := func(when string) {
		t.Helper()
		if _, err := combined("only provenance"); err == nil || !strings.Contains(err.Error(), "send the feedback alone") {
			t.Fatalf("%s: err = %v, want a refusal that says how to send it", when, err)
		}
	}
	alone(nil, []string{"N-0001"})
	refusedWithTheWay("waiting")
	apply(t, repoDir)
	refusedWithTheWay("applied")
	alone([]string{"N-0001"}, nil)
	apply(t, repoDir)
	feedback, triage := answerEvents(t, origin)
	if len(feedback) != 3 || len(triage) != 1 || !slices.ContainsFunc(feedback, func(e domain.Event) bool { return e.Payload["noise"] == "N-0001" }) {
		t.Fatalf("feedback %+v, triage %+v", feedback, triage)
	}
}

// F-0805 crit. 11: the two events of one request have ids of their own, and a
// push that lands late writes neither twice.
func TestAPushOfBothAnswersThatLandsLateIsWrittenOnce(t *testing.T) {
	repoDir, _, origin, _, combined := answeredCard(t)
	mustCombine(t, combined)
	landLate(t, repoDir)
	feedback, triage := answerEvents(t, origin)
	if len(feedback) != 1 || len(triage) != 1 || feedback[0].ID == triage[0].ID {
		t.Fatalf("feedback %+v, triage %+v", feedback, triage)
	}
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v", q)
	}
}

// F-0805 crit. 11: refused only when the queue applies it, because another
// machine skipped the card first, the request says how to save the feedback.
func TestACombinedAnswerSetAsideSaysHowToSaveTheFeedback(t *testing.T) {
	repoDir, _, origin, card, combined := answeredCard(t)
	mustCombine(t, combined)
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	for _, ev := range skipEvents([]string{card}, nil, "theirs", "agent:other", logNow) {
		if err := store.AppendEvent(other, ev); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, other)
	apply(t, repoDir)
	q := mustReadQueue(t, repoDir)
	if len(q) != 1 || !strings.Contains(q[0].Aside, "send the feedback alone") {
		t.Fatalf("queue = %+v, want the request aside with the way out", q)
	}
}
