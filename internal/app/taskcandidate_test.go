package app

import (
	"errors"
	"os"
	"path/filepath"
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

// F-0804 crit. 3
func TestStartRefusesCandidateTask(t *testing.T) {
	for _, c := range []struct {
		parent domain.FeatureState
		want   string
	}{
		{domain.StateCandidate, "'cerne feature approve E-0001'"},
		{domain.StateApproved, "'cerne feature approve T-0001'"},
		{domain.StateRejected, "'cerne feature reject T-0001"},
		{domain.StateSuperseded, "'cerne feature reject T-0001"},
	} {
		repoDir, projDir, _ := newFeatureBackend(t)
		seedFeatureInState(t, repoDir, "E-0001", c.parent)
		seedWithSpec(t, repoDir, store.Feature{ID: "T-0001", Parent: "E-0001", State: domain.StateCandidate}, taskBody+exemptTaskBar)
		_, err := TransitionFeature(repoDir, projDir, "T-0001", domain.ActionStart, "", "", nil)
		if !errors.Is(err, domain.ErrInvalidTransition) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("parent %s: err = %v, want ErrInvalidTransition naming %s", c.parent, err, c.want)
		}
	}
}

// F-0804 crit. 5: while the parent is a candidate the next step asks for the
// parent's approve, never the task's alone; an unready spec still says what.
func TestNextStepCandidateTask(t *testing.T) {
	proj, repo := nextStepRepo(t)
	for _, f := range []store.Feature{
		{ID: "E-0001", Title: "e", State: domain.StateCandidate},
		{ID: "T-0001", Title: "t", Parent: "E-0001", State: domain.StateCandidate, Components: []string{"test"}},
	} {
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
	}
	nextStepDoc(t, repo, "T-0001", "spec.md", completeSpec(taskBody+exemptTaskBar))
	s, err := NextStep(repo, proj, "T-0001")
	if err != nil {
		t.Fatal(err)
	}
	if s.Actor != ActorHuman || !strings.Contains(s.Step, "'cerne feature approve E-0001'") || strings.Contains(s.Step, "approve T-0001") {
		t.Fatalf("step = %+v, want the parent's approve", s)
	}
	nextStepDoc(t, repo, "T-0001", "spec.md", completeSpec(taskBody+"Só testes.\n"))
	if s, err = NextStep(repo, proj, "T-0001"); err != nil || !strings.Contains(s.Step, "bar-missing") || strings.Contains(s.Step, "approve T-0001") {
		t.Fatalf("step = %+v, %v; want what to fix in the spec", s, err)
	}
	// The parent's approve leaves behind a task with an open question.
	nextStepDoc(t, repo, "T-0001", "spec.md", completeSpec(taskBody+"[ESCLARECER: qual cor? | azul | verde]\n\n"+exemptTaskBar))
	s, err = NextStep(repo, proj, "T-0001")
	if err != nil || !strings.Contains(s.Step, "'cerne clarify list T-0001'") || !strings.Contains(s.Step, "stays behind") || strings.Contains(s.Step, "takes T-0001 along") {
		t.Fatalf("step = %+v, %v; want the open clarification answered before the parent's approve", s, err)
	}
}

// F-0804: under the auto gate the agent runs the command it is given, so an
// open clarification gives none.
func TestNextStepCandidateTaskAutoGate(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	rc := "project_id = \"p\"\nbackend = \"b\"\n[gates]\napprove = \"auto\"\n"
	if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte(rc), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []store.Feature{
		{ID: "E-0001", Title: "e", State: domain.StateCandidate},
		{ID: "T-0001", Title: "t", Parent: "E-0001", State: domain.StateCandidate, Components: []string{"test"}},
	} {
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
	}
	for clarify, want := range map[string]string{"": "cerne feature approve E-0001", "[ESCLARECER: qual cor? | azul | verde]\n\n": ""} {
		nextStepDoc(t, repo, "T-0001", "spec.md", completeSpec(taskBody+clarify+exemptTaskBar))
		if s, err := NextStep(repo, proj, "T-0001"); err != nil || s.Command != want {
			t.Errorf("clarify %q: step = %+v, %v; want command %q", clarify, s, err, want)
		}
	}
}

// F-0804: a task whose parent closed is not sent to its own approve.
func TestNextStepCandidateTaskOfClosedParent(t *testing.T) {
	proj, repo := nextStepRepo(t)
	for _, state := range []domain.FeatureState{domain.StateRejected, domain.StateSuperseded} {
		for _, f := range []store.Feature{
			{ID: "E-0001", Title: "e", State: state},
			{ID: "T-0001", Title: "t", Parent: "E-0001", State: domain.StateCandidate, Components: []string{"test"}},
		} {
			if err := store.SaveFeature(repo, f); err != nil {
				t.Fatal(err)
			}
		}
		for _, spec := range []string{taskBody + exemptTaskBar, taskBody + "Só testes.\n"} { // an unready spec is not worth finishing
			nextStepDoc(t, repo, "T-0001", "spec.md", completeSpec(spec))
			s, err := NextStep(repo, proj, "T-0001")
			if err != nil || !strings.Contains(s.Step, "'cerne feature reject T-0001") || strings.Contains(s.Step, "approve T-0001") {
				t.Errorf("parent %s: step = %+v, %v; want the reject", state, s, err)
			}
		}
	}
}

// F-0804 crit. 5: on the tracker too, what is asked for is the parent's approval.
func TestNextStepMirroredCandidateTask(t *testing.T) {
	repo, proj, _ := trackerApproveProject(t, "tracker", "Ready")
	mirror := func(n string) *store.MirrorRef {
		return &store.MirrorRef{Tracker: "pub", ID: n, URL: "https://fake.test/o/pub/" + n}
	}
	for _, c := range []struct {
		parent *store.MirrorRef
		want   string
	}{{nil, "'cerne feature approve E-0001'"}, {mirror("7"), "moves pub 7"}} {
		for _, f := range []store.Feature{
			{ID: "E-0001", Title: "e", State: domain.StateCandidate, Mirror: c.parent},
			{ID: "T-0001", Title: "t", Parent: "E-0001", State: domain.StateCandidate, Components: []string{"test"}, Mirror: mirror("8")},
		} {
			if err := store.SaveFeature(repo, f); err != nil {
				t.Fatal(err)
			}
		}
		nextStepDoc(t, repo, "T-0001", "spec.md", completeSpec(taskBody+exemptTaskBar))
		s, err := NextStep(repo, proj, "T-0001")
		if err != nil || !strings.Contains(s.Step, c.want) || strings.Contains(s.Step, "pub 8") {
			t.Errorf("step = %+v, %v; want %s", s, err, c.want)
		}
	}
}
