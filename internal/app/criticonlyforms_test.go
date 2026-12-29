package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// Every text that lists the bar forms names the critic-only one: the task
// start's refusal, the chat's protocol and the result note of a task.
// F-0772 crit. 1
func TestCriticOnlyFormIsListed(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedWithSpec(t, repoDir, store.Feature{ID: "T-0001", State: domain.StateApproved}, taskBody+"Só testes.\n")
	_, err := TransitionFeature(repoDir, projDir, "T-0001", domain.ActionStart, "", "", nil)
	if !errors.Is(err, ErrTaskBarRequired) || !strings.Contains(err.Error(), `"Barra: só o crítico (…)"`) {
		t.Errorf("start refusal = %v", err)
	}
	for l, want := range map[doclang.Lang]string{doclang.PT: `"Barra: só o crítico (`, doclang.EN: `"Bar: critic only (`} {
		if got := GauntletContract(l); !strings.Contains(got, want) || !strings.Contains(got, "change of behaviour, contract or format with nothing of the same class to compare side by side") {
			t.Errorf("chat protocol of %v lacks the form or when to propose it:\n%s", l, got)
		}
		if got := restmpl.TaskBarNote(l, "x"); !strings.Contains(got, "cerne gauntlet critic") {
			t.Errorf("task note of %v: %s", l, got)
		}
	}
}
