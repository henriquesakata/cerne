package server

import (
	"net/http"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0779 crit. 10
func TestFeatureDetailSaysWhenNoPlanIsRequired(t *testing.T) {
	repoDir, projDir := newBackend(t)
	for id, c := range map[string]struct {
		level string
		want  bool
	}{"F-0001": {"leve", true}, "F-0002": {"padrão", false}, "B-0001": {"padrão", true}, "T-0001": {"padrão", true}} {
		seedFeature(t, repoDir, id, id, domain.StateApproved)
		writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real.\n\n**Nível:** "+c.level))
		var got struct {
			PlanNotRequired bool `json:"plan_not_required"`
		}
		doJSON(t, New(repoDir, projDir, ""), http.MethodGet, "/api/features/"+id, "", &got)
		if got.PlanNotRequired != c.want {
			t.Errorf("%s (%s): plan_not_required = %v, want %v", id, c.level, got.PlanNotRequired, c.want)
		}
	}
}
