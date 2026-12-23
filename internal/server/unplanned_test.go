package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// B-0159: the active works of an approved card with no filled plan say so, so their mark does not say they were planned.
func TestActiveWorkSaysTheCardHasNoPlan(t *testing.T) {
	repoDir, projDir := newBackend(t)
	now := time.Now().UTC()
	seedFeature(t, repoDir, "F-0001", "Na fila, sem plano", domain.StateApproved)
	seedFeature(t, repoDir, "F-0002", "Planejada", domain.StateApproved)
	writeDoc(t, repoDir, "F-0002", "plan.md", realDoc("F-0002", "Plano real."))
	w := store.Work{ID: "W-0001", Title: "fila", State: domain.WorkActive, Actor: "agent", Refs: []string{"F-0001", "F-0002"}, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveWork(repoDir, w); err != nil {
		t.Fatal(err)
	}

	for path, key := range map[string]string{"/api/state": "F-0001", "/api/features/F-0001": "F-0001"} {
		var got struct {
			ActiveWork json.RawMessage `json:"active_work"`
		}
		doJSON(t, New(repoDir, projDir, ""), http.MethodGet, path, "", &got)
		items := []activeWorkItem{}
		if path == "/api/state" {
			var byRef map[string][]activeWorkItem
			if err := json.Unmarshal(got.ActiveWork, &byRef); err != nil {
				t.Fatal(err)
			}
			items = byRef[key]
			if len(byRef["F-0002"]) != 1 || byRef["F-0002"][0].NoPlan {
				t.Fatalf("%s: F-0002 has a plan, got %+v", path, byRef["F-0002"])
			}
		} else if err := json.Unmarshal(got.ActiveWork, &items); err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || !items[0].NoPlan {
			t.Fatalf("%s: %s has no plan, got %+v", path, key, items)
		}
	}
}
