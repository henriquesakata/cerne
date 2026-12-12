package server

import (
	"net/http"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

type firstStepsBody struct {
	FirstSteps []struct {
		Key  string `json:"key"`
		Done bool   `json:"done"`
	} `json:"first_steps"`
}

// TestState_FirstSteps (T-0011): /api/state lists the first steps from the
// event log until a feature is accepted, then an empty list.
func TestState_FirstSteps(t *testing.T) {
	repoDir, projDir := newBackend(t)
	get := func() firstStepsBody {
		var got firstStepsBody
		rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/state", "", &got)
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		return got
	}
	emit := func(id, typ string) {
		ev := domain.Event{ID: id, At: time.Now().UTC(), EntityID: "F-0001", Type: typ, Actor: "human"}
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}

	got := get()
	s := got.FirstSteps
	// F-0580 crit. 7: the interview comes first.
	if len(s) != 4 || s[0].Key != "interview" || s[1].Key != "ask" || s[2].Key != "approve" || s[3].Key != "accept" || s[0].Done || s[1].Done {
		t.Fatalf("fresh project: %+v", s)
	}
	emit("e1", "feature.created")
	if s = get().FirstSteps; !s[1].Done || s[2].Done {
		t.Fatalf("after created: %+v", s)
	}
	emit("e2", "feature.accepted")
	if s = get().FirstSteps; len(s) != 0 {
		t.Fatalf("after accept want empty, got %+v", s)
	}
}

// TestState_KnowledgeFirstSteps (F-0529): in a knowledge project /api/state
// lists note and reference from the event log and says knowledge: true; a code
// project says knowledge: false.
// E-0007 crit. 1
// F-0529 crit. 3, 4
func TestState_KnowledgeFirstSteps(t *testing.T) {
	repoDir, projDir := newBackend(t)
	type body struct {
		firstStepsBody
		Knowledge bool `json:"knowledge"`
	}
	get := func() body {
		var got body
		if rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/state", "", &got); rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		return got
	}
	if got := get(); got.Knowledge || len(got.FirstSteps) != 4 {
		t.Fatalf("code project: %+v", got)
	}
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "p", Backend: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "project.knowledge", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	got := get()
	if !got.Knowledge || len(got.FirstSteps) != 3 || got.FirstSteps[0].Key != "interview" || got.FirstSteps[1].Key != "note" || got.FirstSteps[2].Key != "reference" || got.FirstSteps[0].Done {
		t.Fatalf("fresh knowledge project: %+v", got)
	}
	ev := domain.Event{ID: "e1", At: time.Now().UTC(), EntityID: "N-0001", Type: "note.created", Actor: "agent"}
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	if got = get(); !got.FirstSteps[0].Done || !got.FirstSteps[1].Done || got.FirstSteps[2].Done {
		t.Fatalf("after a note: %+v", got)
	}
}

// F-0589 crit. 4: with the feature flow off the Dashboard's first steps are the
// knowledge ones, with project.knowledge off.
func TestState_FeatureFlowOffGivesKnowledgeFirstSteps(t *testing.T) {
	repoDir, projDir := newBackend(t)
	if err := project.SaveConfig(projDir, project.Config{ProjectID: "p", Backend: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := project.SetSetting(projDir, "features.enabled", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		firstStepsBody
		Knowledge bool `json:"knowledge"`
	}
	if rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/state", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !got.Knowledge || len(got.FirstSteps) != 3 || got.FirstSteps[1].Key != "note" {
		t.Fatalf("flow off: %+v, want the knowledge steps", got)
	}
}
