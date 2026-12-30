package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0797 crit. 6, 7: the plan tab follows the key until the card starts, then
// what the last start recorded.
func TestPlanTabFollowsTheKeyThenTheStart(t *testing.T) {
	repoDir, projDir := newBackend(t)
	for id, st := range map[string]domain.FeatureState{
		"F-0001": domain.StateApproved, "F-0002": domain.StateInDevelopment, "F-0003": domain.StateInDevelopment,
	} {
		seedFeature(t, repoDir, id, id, st)
		writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real.\n\n**Nível:** padrão"))
	}
	ev := domain.NewEvent("F-0003", "feature.started", map[string]string{lint.StartPlanKey: lint.StartPlanWaived}, "t")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key  string
		want map[string]bool
	}{
		{"standard", map[string]bool{"F-0001": false, "F-0002": false, "F-0003": true}},
		{"advanced", map[string]bool{"F-0001": true, "F-0002": false, "F-0003": true}},
	} {
		rc := "project_id = \"demo\"\nbackend = \"b\"\n\n[gates]\nplan = \"" + c.key + "\"\n"
		if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(rc), 0o644); err != nil {
			t.Fatal(err)
		}
		for id, want := range c.want {
			var got struct {
				PlanNotRequired bool `json:"plan_not_required"`
			}
			doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/features/"+id, "", &got)
			if got.PlanNotRequired != want {
				t.Errorf("key %s, %s: plan_not_required = %v, want %v", c.key, id, got.PlanNotRequired, want)
			}
		}
	}
}
