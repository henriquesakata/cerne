package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0804: a task is born with its parent's gate — a candidate under a candidate
// parent, approved along with it.

func newTaskUnder(repoDir, projDir, title, parent, spec string) (store.Feature, error) {
	return CreateTaskWithSpec(repoDir, projDir, title, "", parent, nil, []string{"test"}, spec, false, "", "", "")
}

// F-0804 crit. 1
func TestTaskBirthFollowsParent(t *testing.T) {
	for _, c := range []struct{ parent, want domain.FeatureState }{
		{domain.StateCandidate, domain.StateCandidate},
		{domain.StateApproved, domain.StateApproved},
		{domain.StateInDevelopment, domain.StateApproved},
		{domain.StateDone, domain.StateApproved},
	} {
		repoDir, projDir, _ := newFeatureBackend(t)
		seedFeatureInState(t, repoDir, "E-0001", c.parent)
		tk, err := newTaskUnder(repoDir, projDir, "Passo", "E-0001", "")
		if err != nil {
			t.Fatalf("parent %s: %v", c.parent, err)
		}
		if got := reload(t, repoDir, tk.ID); got.State != c.want || got.Parent != "E-0001" {
			t.Errorf("parent %s: task = %s under %q, want %s under E-0001", c.parent, got.State, got.Parent, c.want)
		}
	}
}

// F-0804 crit. 4
func TestTaskRefusedUnderCandidateBug(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "B-0001", domain.StateCandidate)
	_, err := newTaskUnder(repoDir, projDir, "Passo", "B-0001", "")
	if !errors.Is(err, errCandidateBugParent) {
		t.Fatalf("err = %v, want errCandidateBugParent", err)
	}
	if _, err := store.LoadFeature(repoDir, "T-0001"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a refused task must write nothing, LoadFeature err = %v", err)
	}
}

// F-0804 crit. 2
func TestParentApproveCarriesCandidateTasks(t *testing.T) {
	for _, review := range []string{"", "required"} {
		t.Run("spec_review="+review, func(t *testing.T) {
			t.Setenv("CERNE_ACTOR", "") // the parent's approve is a person's act
			repoDir, projDir, _ := newFeatureBackend(t)
			if err := project.SaveConfig(projDir, project.Config{ProjectID: "p", Gates: project.GatesConfig{SpecReview: review}}); err != nil {
				t.Fatal(err)
			}
			seedWithSpec(t, repoDir, store.Feature{ID: "E-0001", State: domain.StateCandidate, Components: []string{"test"}}, taskBody+namedTaskBar)
			ready, err := newTaskUnder(repoDir, projDir, "Passo um", "E-0001", completeSpec(taskBody+"Barra: herdada de E-0001\n"))
			if err != nil {
				t.Fatal(err)
			}
			held, err := newTaskUnder(repoDir, projDir, "Passo dois", "E-0001", completeSpec(taskBody+"Só testes.\n"))
			if err != nil {
				t.Fatal(err)
			}
			if review == "required" { // every standard spec needs a recorded round
				for _, id := range []string{"E-0001", ready.ID, held.ID} {
					imps, err := ApproveReadiness(repoDir, projDir, id)
					if err != nil || !containsUnreviewed(imps) {
						t.Fatalf("%s: imps = %+v, %v; want spec-unreviewed", id, imps, err)
					}
				}
			}
			out, err := TransitionFeature(repoDir, projDir, "E-0001", domain.ActionApprove, "", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			want := domain.StateApproved
			if review == "required" {
				want = domain.StateCandidate
			}
			if got := reload(t, repoDir, ready.ID).State; got != want {
				t.Errorf("ready task = %s, want %s\n%v", got, want, out.Cascade)
			}
			if got := reload(t, repoDir, held.ID).State; got != domain.StateCandidate {
				t.Errorf("held task = %s, want candidate", got)
			}
			if lines := strings.Join(out.Cascade, "\n"); !strings.Contains(lines, held.ID+" stays in candidate: ") {
				t.Errorf("cascade lines lack the held task's reason:\n%s", lines)
			}
			// The one left behind is approved alone.
			seedWithSpec(t, repoDir, reload(t, repoDir, held.ID), taskBody+exemptTaskBar)
			if _, err := TransitionFeature(repoDir, projDir, held.ID, domain.ActionApprove, "", "", nil); err != nil {
				t.Fatalf("approve %s alone: %v", held.ID, err)
			}
		})
	}
}

func containsUnreviewed(imps []ApproveImpediment) bool {
	for _, im := range imps {
		if isSpecUnreviewed(im) {
			return true
		}
	}
	return false
}

// F-0804 crit. 1: a pending promoted to a task follows the same birth rule.
func TestPromotePendingToTaskUnderCandidate(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateCandidate, "spec.md")
	p, err := CreatePending(repoDir, projDir, "Tratar o caso Y", "", "F-0001", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	_, task, err := PromotePending(repoDir, projDir, p.ID, "task", "", false)
	if err != nil || task.State != domain.StateCandidate {
		t.Fatalf("task = %+v, %v; want a candidate T-", task, err)
	}
}
