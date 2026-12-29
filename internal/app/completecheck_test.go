package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// markOneCriterion starts F-0001 after the criterion-test rule and marks only
// criterion 1 in the project's tests, so 2 to 4 are pending.
func markOneCriterion(t *testing.T, repoDir, projDir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(projDir, "a_test.go"), []byte("package x\n// F-0001 crit. 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev := domain.NewEvent("F-0001", "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed start"); err != nil {
		t.Fatal(err)
	}
}

// wantAll checks that err matches every sentinel and names every text.
func wantAll(t *testing.T, err error, sentinels []error, texts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("complete accepted")
	}
	for _, s := range sentinels {
		if !errors.Is(err, s) {
			t.Errorf("err does not match %v:\n%v", s, err)
		}
	}
	for _, w := range texts {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err lacks %q:\n%v", w, err)
		}
	}
}

// F-0770 crit. 2, 4
func TestCompleteListsEveryProblemAtOnce(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCompletable(t, repoDir, gateSpecNumbered, resultBody("", ""))
	markOneCriterion(t, repoDir, projDir)

	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	wantAll(t, err, []error{ErrResultIncomplete, ErrCriterionTestMissing},
		"2 problems", "\n1. ", "\n2. ", "Gauntlet", "F-0001 crit. N")
}

// F-0770 crit. 2: a card sent back and a paid pending join the same list.
func TestCompleteListsSentBackAndPaidPending(t *testing.T) {
	repoDir, projDir := sentBackCard(t, "o botão sumiu")
	if err := store.SavePending(repoDir, store.Pending{ID: "P-0001", Title: "Debt", State: domain.PendingPromoted, PromotedTo: "F-0001"}); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed pending"); err != nil {
		t.Fatal(err)
	}

	_, err := TransitionFeatureForce(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil, true)
	wantAll(t, err, []error{ErrSentBackResultUnchanged, ErrPaidPendingUncited}, "problems", "o botão sumiu", "P-0001")
}

// F-0770 crit. 2: another session holding the card is refused alone, before
// the list.
func TestCompleteHeldCardRefusesBeforeTheList(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCompletable(t, repoDir, gateSpecNumbered, resultBody("", ""))
	seedActiveWork(t, repoDir, "W-0001", "outro-agente", "F-0001", false)

	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	if !errors.Is(err, ErrActiveWorkElsewhere) || errors.Is(err, ErrResultIncomplete) {
		t.Fatalf("err = %v, want only ErrActiveWorkElsewhere", err)
	}
}

// F-0770 crit. 2: one problem keeps the text it has today, and an empty result
// is not listed again as missing evidence.
func TestCompleteOneProblemKeepsItsText(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCompletable(t, repoDir, gateSpecNumbered, "")

	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	if !errors.Is(err, domain.ErrGateResultRequired) || errors.Is(err, ErrResultIncomplete) || strings.Contains(err.Error(), "problems:") {
		t.Fatalf("err = %v, want the document gate alone", err)
	}
}

// B-0181: a result that still asks something is not finished. A question shown
// as code is an example, and a criterion said PENDENTE is a declared state.
func TestCompleteRefusesAnOpenQuestionInTheResult(t *testing.T) {
	body := func(line string) string { return resultBody(gateCite1234+"\n"+line+"\n", gateGauntletNA) }

	t.Run("open", func(t *testing.T) {
		repoDir, projDir, _ := newFeatureBackend(t)
		seedCompletable(t, repoDir, gateSpecNumbered, body("[ESCLARECER: qual foi a saída do teste?]"))
		_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
		wantAll(t, err, []error{ErrResultIncomplete}, "1 open question", "qual foi a saída do teste?", "result.md")
	})
	t.Run("code and pending", func(t *testing.T) {
		repoDir, projDir, _ := newFeatureBackend(t)
		seedCompletable(t, repoDir, gateSpecNumbered, body("- critério 4: PENDENTE, depende da release; a forma é `[ESCLARECER: x]`"))
		if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil); err != nil {
			t.Fatalf("complete refused: %v", err)
		}
	})
}
