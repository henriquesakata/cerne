package app

import (
	"errors"
	"path/filepath"
	"slices"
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

// F-0805 crit. 11: a later feedback supersedes a combined answer, so saying it
// again is a third request; applied, its skip is already in and only the
// feedback is written.
func TestCombinedThenFeedbackThenCombinedIsThreeRequests(t *testing.T) {
	repoDir, projDir, origin, card, combined := answeredCard(t)
	first := mustCombine(t, combined)
	if _, err := EnqueueNoteFeedback(repoDir, projDir, filepath.Dir(repoDir), card, nil, []string{"N-0001"}, "", logNow); err != nil {
		t.Fatal(err)
	}
	third := mustCombine(t, combined)
	if q := mustReadQueue(t, repoDir); len(q) != 3 || third == first {
		t.Fatalf("queue = %+v", q)
	}
	apply(t, repoDir)
	feedback, triage := answerEvents(t, origin)
	if q := mustReadQueue(t, repoDir); len(q) != 0 {
		t.Fatalf("queue = %+v", q)
	}
	if len(feedback) != 3 || len(triage) != 1 || !slices.ContainsFunc(feedback, func(e domain.Event) bool { return e.Payload["noise"] == "N-0001" }) {
		t.Fatalf("feedback %+v, triage %+v", feedback, triage)
	}
	// Another reason is another triage, refused as ever.
	if _, err := combined("something else"); !errors.Is(err, ErrAlreadyTriaged) {
		t.Fatalf("another reason = %v", err)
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
